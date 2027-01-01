import React from 'react';
import { useTranslation } from 'react-i18next';
import { Paperclip, Send, Square, X } from 'lucide-react';

import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Textarea } from '@/components/ui/textarea';
import type { ChatFile, ChatSkill } from './chatApi';

interface ChatComposerProps {
  value: string;
  onChange: (value: string) => void;
  onSend: () => void;
  onStop: () => void;
  streaming: boolean;
  busy?: boolean;
  disabled?: boolean;
  files: ChatFile[];
  selectedFileIds: number[];
  onToggleFile: (id: number) => void;
  onUpload: (files: File[]) => void;
  skills: ChatSkill[];
  selectedSkillIds: number[];
  onToggleSkill: (id: number) => void;
}

const ChatComposer: React.FC<ChatComposerProps> = ({
  value, onChange, onSend, onStop, streaming, disabled, busy, files, selectedFileIds, onToggleFile,
  onUpload, skills, selectedSkillIds, onToggleSkill,
}) => {
  const { t } = useTranslation();
  const fileInputRef = React.useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = React.useState(false);
  const canAttach = !busy && !streaming;
  const canSend = !busy && !disabled && !streaming && (!!value.trim() || selectedFileIds.length > 0);

  const handleKeyDown = (event: React.KeyboardEvent) => {
    // Mobile Enter inserts a newline. Desktop Enter submits; IME composition
    // and Shift+Enter always stay in the composer.
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing &&
      (event.ctrlKey || event.metaKey || !matchMedia('(pointer: coarse)').matches)) {
      event.preventDefault();
      if (canSend) onSend();
    }
  };

  return (
    <div className={'shrink-0 border-t px-3 pt-2.5 pb-3.5 ' + (dragging ? 'bg-accent outline-2 outline-primary' : '')}
      onDragOver={(event) => {
        if (event.dataTransfer.types.includes('Files')) {
          event.preventDefault();
          if (canAttach) setDragging(true);
        }
      }}
      onDragLeave={(event) => { if (!(event.relatedTarget instanceof Node) || !event.currentTarget.contains(event.relatedTarget)) setDragging(false); }}
      onDrop={(event) => {
        if (!event.dataTransfer.types.includes('Files')) return;
        event.preventDefault();
        setDragging(false);
        if (canAttach) onUpload(Array.from(event.dataTransfer.files));
      }}>
      {(selectedFileIds.length > 0 || selectedSkillIds.length > 0) && (
        <div className='mb-2 flex max-h-24 flex-wrap gap-1 overflow-y-auto'>
          {selectedFileIds.map((id) => {
            const file = files.find((item) => item.id === id);
            return (
              <Badge key={`f-${id}`} variant='secondary' asChild>
                <button type='button' className='max-w-full cursor-pointer' onClick={() => onToggleFile(id)} disabled={!canAttach} title={t('chat.removeAttachment')}>
                  <X className='size-3 shrink-0' /> <span className='truncate'>{file ? file.name : `#${id}`}</span>
                </button>
              </Badge>
            );
          })}
          {selectedSkillIds.map((id) => {
            const skill = skills.find((item) => item.id === id);
            return (
              <Badge key={`s-${id}`} variant='outline' asChild>
                <button type='button' className='cursor-pointer' disabled={!canAttach} onClick={() => onToggleSkill(id)} title={t('chat.removeSkill')}>
                  <X className='size-3' /> {skill ? skill.name : `#${id}`}
                </button>
              </Badge>
            );
          })}
        </div>
      )}
      <div className='flex items-end gap-2'>
        <Button type='button' variant='ghost' size='icon' className='size-10 shrink-0' title={t('chat.attachFile')} aria-label={t('chat.attachFile')}
          disabled={!canAttach} onClick={() => fileInputRef.current?.click()}><Paperclip /></Button>
        <input ref={fileInputRef} type='file' multiple
          accept='image/*,text/*,.txt,.md,.json,.csv,.log,.xml,.yaml,.yml,.pdf,.docx,.xlsx,.pptx'
          hidden disabled={!canAttach}
          onChange={(event) => {
            const picked = Array.from(event.target.files ?? []);
            if (picked.length && canAttach) onUpload(picked);
            event.target.value = '';
          }} />
        <Textarea
          readOnly={busy}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={handleKeyDown}
          onPaste={(event) => {
            const files = Array.from(event.clipboardData.files);
            if (files.length && canAttach) { event.preventDefault(); onUpload(files); }
          }}
          aria-label={t('chat.inputPlaceholder')}
          placeholder={dragging ? t('chat.dropFiles') : t('chat.inputPlaceholder')}
          className='min-h-16 min-w-0 flex-1 text-base'
        />
        {streaming ? (
          <Button className='size-10 shrink-0 sm:w-auto' variant='destructive' onClick={onStop} title={t('chat.stop')} aria-label={t('chat.stop')}>
            <Square /> <span className='hidden sm:inline'>{t('chat.stop')}</span>
          </Button>
        ) : (
          <Button className='size-10 shrink-0 sm:w-auto' onClick={onSend} disabled={!canSend} aria-label={t('chat.send')}>
            <Send /> <span className='hidden sm:inline'>{t('chat.send')}</span>
          </Button>
        )}
      </div>
      <div className='mt-2 flex flex-wrap items-center gap-2'>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant='outline' size='sm' disabled={!canAttach}>
              {t('chat.selectSkills')}{selectedSkillIds.length > 0 && ` (${selectedSkillIds.length})`}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align='start' className='w-64'>
            {skills.filter((skill) => skill.enabled).length === 0 && (
              <div className='text-muted-foreground px-2 py-1.5 text-sm'>{t('chat.noSkills')}</div>
            )}
            {skills.filter((skill) => skill.enabled).map((skill) => (
              <DropdownMenuCheckboxItem key={skill.id} checked={selectedSkillIds.includes(skill.id)}
                onCheckedChange={() => onToggleSkill(skill.id)} onSelect={(event) => event.preventDefault()}>
                {skill.name}
              </DropdownMenuCheckboxItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        <span className='text-muted-foreground text-xs'>{busy ? t('chat.uploading') : t('chat.attachHint')}</span>
      </div>
    </div>
  );
};
export default ChatComposer;
