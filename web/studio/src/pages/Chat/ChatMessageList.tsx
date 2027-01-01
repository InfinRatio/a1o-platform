import React from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import DOMPurify from 'dompurify';
import { marked } from 'marked';
import { ArrowDown, Copy, Pencil, Wrench } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { showError, showSuccess } from '@/helpers/utils';

import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import { knowledgeSourceUrl, type KnowledgeSource } from '@/pages/Workspace/knowledgeApi';

export interface DisplayToolCall {
  id: string;
  name: string;
  arguments: string;
}

export interface DisplayToolResult {
  id: string;
  name: string;
  content: string;
  isError: boolean;
}

export interface DisplayAttachment {
  id: number;
  name: string;
  kind: 'text' | 'image';
}

export interface DisplayMessage {
  id: number;
  role: 'user' | 'assistant' | 'tool';
  content: string;
  streaming?: boolean;
  error?: string;
  toolCalls?: DisplayToolCall[];
  toolResult?: DisplayToolResult;
  attachments?: DisplayAttachment[];
  fileIds?: number[];
  compacted?: boolean;
  sources?: KnowledgeSource[];
}

// renderMarkdown sanitizes model output before it enters the DOM.
function renderMarkdown(text: string): string {
  const html = marked.parse(text, { async: false }) as string;
  return DOMPurify.sanitize(html);
}

const MessageBubble: React.FC<{ message: DisplayMessage; onEdit?: (message: DisplayMessage) => void }> = ({ message, onEdit }) => {
  const { t } = useTranslation();
  if (message.role === 'tool') {
    const result = message.toolResult;
    return (
      <div className='my-2 ms-12'>
        <div
          className={cn(
            'max-h-60 overflow-auto rounded-md border p-3 text-sm whitespace-pre-wrap',
            result?.isError ? 'border-destructive/30 bg-destructive/5' : 'bg-muted/60'
          )}
        >
          <Badge variant={result?.isError ? 'destructive' : 'secondary'} className='mb-2'>
            {result?.isError ? t('chat.toolFailed') : t('chat.toolResult')} · {result?.name}
          </Badge>
          <div>{message.content}</div>
        </div>
      </div>
    );
  }
  if (message.compacted) {
    return (
      <div className='my-2 text-center'>
        <Badge variant='outline' className='text-muted-foreground'>
          {t('chat.compacted')}
        </Badge>
      </div>
    );
  }
  const isUser = message.role === 'user';
  return (
    <div
      className={cn('my-3 flex', isUser ? 'justify-end' : 'justify-start')}
    >
      <div
        className={cn(
          'min-w-0 max-w-[90%] sm:max-w-[82%] rounded-2xl px-3 sm:px-4 py-2.5 text-sm break-words',
          isUser ? 'bg-primary text-primary-foreground' : 'bg-muted'
        )}
      >
        {message.attachments && message.attachments.length > 0 && (
          <div className='mb-2 flex flex-wrap gap-1'>
            {message.attachments.map((file) => (
              <Badge
                key={file.id}
                variant={isUser ? 'secondary' : 'outline'}
                className={isUser ? 'bg-primary-foreground/15 text-primary-foreground' : ''}
              >
                {file.kind === 'image' ? '🖼' : '📄'} {file.name}
              </Badge>
            ))}
          </div>
        )}
        {isUser ? (
          <div dir='auto' className='whitespace-pre-wrap'>{message.content}</div>
        ) : (
          <div
            dir='auto'
            className='chat-markdown overflow-wrap:anywhere'
            dangerouslySetInnerHTML={{ __html: renderMarkdown(message.content || '') }}
          />
        )}
        {message.toolCalls && message.toolCalls.length > 0 && (
          <div className='mt-2 flex flex-wrap gap-1'>
            {message.toolCalls.map((call) => (
              <Badge key={call.id} variant='outline'>
                <Wrench className='size-3' /> {call.name}
              </Badge>
            ))}
          </div>
        )}
        {!!message.sources?.length && (
          <div className='mt-3 border-t pt-2 text-xs'>
            <p className='mb-1 font-medium'>{t('knowledge.sources')}</p>
            <ul className='space-y-1'>
              {message.sources.map((source) => (
                <li key={source.label}>
                  <Link
                    className='text-primary break-words underline underline-offset-2'
                    to={knowledgeSourceUrl(source.document_id, source.start_line, source.end_line)}
                    target='_blank'
                    rel='noopener noreferrer'
                  >
                    [{source.label}] {source.name}{source.heading ? ` · ${source.heading}` : ''} · {t('knowledge.lines', {
                      start: source.start_line, end: source.end_line,
                    })}
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        )}
        {message.error && (
          <div className='mt-2 text-xs text-destructive'>{message.error}</div>
        )}
        {message.streaming && <span className='chat-cursor'>▍</span>}
        {!message.streaming && (message.content || (isUser && onEdit)) && (
          <div className='mt-2 flex flex-wrap gap-1'>
            {message.content && <Button variant='ghost' size='icon-sm' className={isUser ? 'text-primary-foreground hover:bg-primary-foreground/10 hover:text-primary-foreground' : ''} title={t('chat.copyMessage')} aria-label={t('chat.copyMessage')}
              onClick={() => void (async () => {
                try { await navigator.clipboard.writeText(message.content); showSuccess(t('chat.copiedMessage')); }
                catch { showError(t('chat.copyFailed')); }
              })()}><Copy /></Button>}
            {isUser && message.id > 0 && onEdit && <Button onClick={() => onEdit(message)} variant='ghost' size='icon-sm' className='text-primary-foreground hover:bg-primary-foreground/10 hover:text-primary-foreground' title={t('chat.editMessage')} aria-label={t('chat.editMessage')}><Pencil /></Button>}
          </div>
        )}
      </div>
    </div>
  );
};

const ChatMessageList: React.FC<{
  messages: DisplayMessage[];
  emptyHint: string;
  onEdit?: (message: DisplayMessage) => void;
}> = ({ messages, emptyHint, onEdit }) => {
  const { t } = useTranslation();
  const scroller = React.useRef<HTMLDivElement>(null);
  const follows = React.useRef(true);
  const [following, setFollowing] = React.useState(true);
  React.useLayoutEffect(() => {
    const node = scroller.current;
    if (node && follows.current) node.scrollTop = node.scrollHeight;
  }, [messages]);
  const jump = () => {
    follows.current = true;
    setFollowing(true);
    if (scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight;
  };
  return (
    <div className='relative min-h-0 flex-1'>
      <div ref={scroller} className='h-full overflow-y-auto overscroll-contain px-3 py-3'
        onScroll={() => {
          const node = scroller.current;
          if (!node) return;
          const atBottom = node.scrollHeight - node.clientHeight - node.scrollTop < 72;
          follows.current = atBottom;
          setFollowing(atBottom);
        }}>
        {messages.length === 0 && (
          <div className='text-muted-foreground mt-12 text-center text-sm'>{emptyHint}</div>
        )}
        {messages.map((message, index) => (
          <MessageBubble key={message.id || `m-${index}`} message={message} onEdit={onEdit} />
        ))}
      </div>
      {!following && <Button className='absolute bottom-3 start-1/2 -translate-x-1/2 shadow-md' variant='outline' size='sm' onClick={jump}><ArrowDown /> {t('chat.jumpLatest')}</Button>}
    </div>
  );
};
export default ChatMessageList;
