import { useTranslation } from 'react-i18next';
import { isAdmin } from '@/helpers/utils';

export function ModelAccess({
  empty,
  restricted,
  quota,
}: {
  empty: boolean;
  restricted: boolean;
  quota?: number;
}) {
  const { t } = useTranslation();
  const blocked = empty || restricted;
  if (!blocked && !(typeof quota === 'number' && quota <= 0)) return null;
  const admin = isAdmin();
  return (
    <div
      role='status'
      className='flex flex-wrap items-center justify-between gap-3 rounded-lg bg-muted px-4 py-3 text-sm'
    >
      {t(empty ? 'access.empty' : restricted ? 'access.group' : 'access.quota')}
      <a
        className='font-medium underline underline-offset-4'
        href={
          blocked
            ? admin
              ? '/admin/channel'
              : '/models'
            : '/account?tab=redeem'
        }
      >
        {t(
          blocked
            ? admin
              ? 'auth.header.admin'
              : 'studio.home.models.title'
            : 'studio.account.tabs.redeem',
        )}
      </a>
    </div>
  );
}
