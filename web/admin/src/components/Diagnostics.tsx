import React, { useEffect, useState } from 'react';
import { Alert, Button, Descriptions, Space, Tag } from 'antd';
import { useTranslation } from 'react-i18next';
import { API } from '../helpers';

type Report = {
  checks: Record<string, boolean>;
  driver: string;
  sandbox: boolean;
  network: boolean;
};

export default function Diagnostics() {
  const { t } = useTranslation();
  const [report, setReport] = useState<Report | null>();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    API.get('/api/diagnostics')
      .then(({ data }) => {
        if (active) setReport(data.success ? data.data : null);
      })
      .catch(() => {
        if (active) setReport(null);
      });
    return () => {
      active = false;
    };
  }, [attempt]);
  return (
    <Space direction='vertical' size='middle' style={{ width: '100%' }}>
      <Space>
        <Button
          loading={report === undefined}
          onClick={() => {
            setReport(undefined);
            setAttempt(attempt + 1);
          }}
        >
          {t('release.refresh')}
        </Button>
        <a
          href='https://github.com/InfinRatio/a1o-platform/blob/main/docs/release.md'
          target='_blank'
          rel='noreferrer'
        >
          {t('release.guide')}
        </a>
      </Space>
      {report === null && <Alert type='error' message={t('release.error')} />}
      {report && (
        <Descriptions bordered column={2} size='small'>
          {!('redis' in report.checks) && (
            <Descriptions.Item label='Redis'>
              {t('release.redisOff')}
            </Descriptions.Item>
          )}
          {Object.entries(report.checks).map(([name, ok]) => (
            <Descriptions.Item
              key={name}
              label={t('release.' + name, { defaultValue: name })}
            >
              <Tag color={ok ? 'green' : 'orange'}>
                {t(ok ? 'release.ok' : 'release.fail')}
              </Tag>
              {name === 'database' && report.driver}
            </Descriptions.Item>
          ))}
          <Descriptions.Item label={t('release.sandbox')}>
            {t(report.sandbox ? 'release.enabled' : 'release.disabled')}
          </Descriptions.Item>
          <Descriptions.Item label={t('release.network')}>
            {t(report.network ? 'release.enabled' : 'release.disabled')}
          </Descriptions.Item>
        </Descriptions>
      )}
    </Space>
  );
}
