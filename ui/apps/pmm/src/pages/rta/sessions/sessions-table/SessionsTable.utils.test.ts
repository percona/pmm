import { describe, it, expect } from 'vitest';
import { ServiceType } from 'types/services.types';
import { RealtimeSessionStatus } from 'types/rta.types';
import {
  TEST_REAL_TIME_SESSION,
  TEST_REAL_TIME_SESSION_MYSQL,
} from 'utils/testStubs';
import { getSessionRows } from './SessionsTable.utils';

describe('getSessionRows', () => {
  it('carries the technology onto standalone service rows', () => {
    const [row] = getSessionRows([
      { ...TEST_REAL_TIME_SESSION_MYSQL, clusterName: '' },
    ]);

    expect(row.type).toBe('service');
    expect(row.serviceType).toBe(ServiceType.mysql);
  });

  it('gives a cluster row the technology its services share', () => {
    const [row] = getSessionRows([
      TEST_REAL_TIME_SESSION_MYSQL,
      {
        ...TEST_REAL_TIME_SESSION_MYSQL,
        serviceId: 'service-4',
        serviceName: 'Service 4',
      },
    ]);

    expect(row.type).toBe('cluster');
    expect(row.serviceType).toBe(ServiceType.mysql);
    expect(row.serviceSessions).toHaveLength(2);
  });

  it('leaves a cluster row without a technology when its services disagree', () => {
    const [row] = getSessionRows([
      { ...TEST_REAL_TIME_SESSION_MYSQL, clusterName: 'mixed' },
      {
        ...TEST_REAL_TIME_SESSION,
        clusterName: 'mixed',
        status: RealtimeSessionStatus.running,
      },
    ]);

    expect(row.type).toBe('cluster');
    expect(row.serviceType).toBeUndefined();
  });
});

describe('getSessionRows status message', () => {
  it('carries the agent status message onto the service row', () => {
    const [cluster] = getSessionRows([
      {
        ...TEST_REAL_TIME_SESSION_MYSQL,
        status: RealtimeSessionStatus.error,
        statusMessage: 'performance_schema is disabled',
      },
    ]);

    expect(cluster.statusMessage).toBeUndefined();
    expect(cluster.serviceSessions[0].statusMessage).toBe(
      'performance_schema is disabled'
    );
  });
});

describe('getSessionRows cluster warnings', () => {
  const session = (serviceId: string, statusMessage?: string) => ({
    ...TEST_REAL_TIME_SESSION_MYSQL,
    serviceId,
    serviceName: serviceId,
    status: RealtimeSessionStatus.running,
    statusMessage,
  });

  it('gathers the warnings of its running services, naming each service', () => {
    const [cluster] = getSessionRows([
      session('mysql-1'),
      session(
        'mysql-2',
        'The consumer is disabled.\nThe instrument is disabled.'
      ),
      session('mysql-3', 'The instrument is disabled.'),
    ]);

    expect(cluster.type).toBe('cluster');
    expect(cluster.status).toBe(RealtimeSessionStatus.running);
    expect(cluster.statusMessage).toBe(
      'mysql-2: The consumer is disabled.\nmysql-2: The instrument is disabled.\nmysql-3: The instrument is disabled.'
    );
  });

  it('stays plain when no service has a warning', () => {
    const [cluster] = getSessionRows([session('mysql-1'), session('mysql-2')]);

    expect(cluster.statusMessage).toBeUndefined();
  });
});

describe('getSessionRows cluster status', () => {
  const session = (serviceId: string, status: RealtimeSessionStatus) => ({
    ...TEST_REAL_TIME_SESSION_MYSQL,
    serviceId,
    serviceName: serviceId,
    status,
  });

  it('runs only when every service runs', () => {
    const [cluster] = getSessionRows([
      session('mysql-1', RealtimeSessionStatus.running),
      session('mysql-2', RealtimeSessionStatus.running),
    ]);

    expect(cluster.status).toBe(RealtimeSessionStatus.running);
  });

  it('surfaces an Error service over Down and Unspecified ones', () => {
    const [cluster] = getSessionRows([
      session('mysql-1', RealtimeSessionStatus.running),
      session('mysql-2', RealtimeSessionStatus.down),
      session('mysql-3', RealtimeSessionStatus.error),
      session('mysql-4', RealtimeSessionStatus.unspecified),
    ]);

    expect(cluster.status).toBe(RealtimeSessionStatus.error);
    expect(cluster.serviceSessions.map((service) => service.status)).toEqual([
      RealtimeSessionStatus.running,
      RealtimeSessionStatus.down,
      RealtimeSessionStatus.error,
      RealtimeSessionStatus.unspecified,
    ]);
  });

  it('surfaces a Down service over Unspecified ones', () => {
    const [cluster] = getSessionRows([
      session('mysql-1', RealtimeSessionStatus.running),
      session('mysql-2', RealtimeSessionStatus.unspecified),
      session('mysql-3', RealtimeSessionStatus.down),
    ]);

    expect(cluster.status).toBe(RealtimeSessionStatus.down);
  });

  it('stays Unspecified when no service failed', () => {
    const [cluster] = getSessionRows([
      session('mysql-1', RealtimeSessionStatus.running),
      session('mysql-2', RealtimeSessionStatus.unspecified),
    ]);

    expect(cluster.status).toBe(RealtimeSessionStatus.unspecified);
    expect(cluster.statusMessage).toBeUndefined();
  });
});
