import path from 'node:path';
import pmmTest from '@fixtures/pmmTest';
import { S3LocationConfig } from '@api/backups.api';
import { exporters, lifecycleServer, nameSuffix, serverKeyPath } from '@helpers/encryption.helper';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

pmmTest.describe.configure({ mode: 'default' });

const targetImage = process.env.DOCKER_VERSION || 'perconalab/pmm-server:3-dev-latest';
const releasedImage = 'percona/pmm-server:3.11.0';
// The last release whose key rotation double-encrypted TLS credentials (PMM-15188). It has no arm64 image.
const rotationBugImage = 'percona/pmm-server:3.9.0';
const legacyPlatform = 'linux/amd64';
const legacyUnavailable = !!process.env.CI && process.arch === 'arm64';
const volume = 'pmm-encryption-lifecycle';
const oldKeyPath = '/srv/pmm-encryption_old.key';
const mongoContainer = 'mongo-encryption';
const postgresContainer = 'postgres';
const mongoTlsDir = 'output/mongo-encryption-tls';
const readOnlyKeyDir = path.resolve('output/encryption-read-only-key');
const mysqlTlsUser = { password: 'QA15194-tls-secret', username: 'pmm_encryption_tls' };
const mysqlUser = { password: 'QA15194-secret', username: 'pmm_encryption_plain' };
const s3Config: S3LocationConfig = {
  access_key: 'pmm-encryption-access',
  bucket_name: 'pmm-encryption',
  endpoint: 'http://minio-encryption:9000',
  secret_key: 'pmm-encryption-secret',
};
const messages = {
  backupStored: 'Stored the pre-migration values of rewritten rows in /srv/pmm-encryption-migration-backup-',
  keyMismatch: `the encryption key at ${serverKeyPath} cannot decrypt stored credentials (`,
  keyMissing: `encryption key not found at ${serverKeyPath}, but the database contains data encrypted with it`,
  lost: 'stored credential(s) cannot be recovered',
  oldKeyUsed: `Using the previous encryption key at ${oldKeyPath}`,
  valueCorrupted: 'the key file does not match this database, or the values are corrupted',
};
let psContainer = '';
const mainServerCleanup = {
  locationNames: [] as string[],
  nodeIds: [] as string[],
  rtaServiceIds: [] as string[],
};

pmmTest.beforeAll(async ({ cliHelper, credentials, dockerHelper, encryptionHelper }) => {
  // encryption.test.ts leaves its second PMM Server running; three at once slow every start here.
  cliHelper.execSilent('docker stop pmm-server-encryption');
  cliHelper.execute(`docker pull --quiet ${releasedImage}`).assertSuccess();

  if (!legacyUnavailable) {
    cliHelper.execute(`docker pull --quiet --platform ${legacyPlatform} ${rotationBugImage}`).assertSuccess();
  }

  encryptionHelper.writeTlsFiles(mongoTlsDir, mongoContainer);
  cliHelper
    .execute(
      'docker compose -f docker-compose.yml --profile encryption up -d --wait postgres minio-encryption',
    )
    .assertSuccess();
  // mongod reads its certificates on start only, and they were just regenerated.
  cliHelper
    .execute(
      'docker compose -f docker-compose.yml --profile encryption up -d --wait --force-recreate mongo-encryption',
    )
    .assertSuccess();
  await expect(() =>
    cliHelper
      .execute(
        `docker exec minio-encryption sh -c "mc alias set local http://127.0.0.1:9000 ${s3Config.access_key} ${s3Config.secret_key} && mc mb --ignore-existing local/${s3Config.bucket_name}"`,
      )
      .assertSuccess(),
  ).toPass({ intervals: [Timeouts.TWO_SECONDS], timeout: Timeouts.ONE_MINUTE });

  psContainer = dockerHelper.getContainerName('ps_pmm');
  cliHelper
    .execute(
      `docker exec ${psContainer} mysql -uroot -p${credentials.perconaServer.password} -e "` +
        `CREATE USER IF NOT EXISTS '${mysqlTlsUser.username}'@'%' IDENTIFIED WITH mysql_native_password BY '${mysqlTlsUser.password}' REQUIRE SSL; ` +
        `CREATE USER IF NOT EXISTS '${mysqlUser.username}'@'%' IDENTIFIED WITH mysql_native_password BY '${mysqlUser.password}'; ` +
        `GRANT SELECT, PROCESS, REPLICATION CLIENT, RELOAD ON *.* TO '${mysqlTlsUser.username}'@'%', '${mysqlUser.username}'@'%'; ` +
        `GRANT SELECT ON performance_schema.* TO '${mysqlTlsUser.username}'@'%', '${mysqlUser.username}'@'%';"`,
    )
    .assertSuccess();
});

pmmTest.beforeEach(async ({ encryptionHelper }) => {
  await encryptionHelper.removeServer(volume);
});

pmmTest.afterEach(async ({ api, cliHelper, encryptionHelper }) => {
  const errors: unknown[] = [];

  const attempt = async (step: () => unknown) => {
    try {
      await step();
    } catch (error) {
      errors.push(error);
    }
  };

  await attempt(() => encryptionHelper.removeServer(volume));
  await attempt(() => cliHelper.execSilent(`rm -rf ${readOnlyKeyDir}`).assertSuccess());

  for (const serviceId of mainServerCleanup.rtaServiceIds.splice(0)) {
    await attempt(async () => {
      expect((await api.realTimeAnalyticsApi.stopRealTimeAnalytics(serviceId)).status()).toEqual(200);
    });
  }

  const locationNames = mainServerCleanup.locationNames.splice(0);

  await attempt(async () => {
    for (const { location_id, name } of locationNames.length ? await api.backupsApi.getLocations() : []) {
      if (locationNames.includes(name)) await api.backupsApi.removeLocation(location_id, true);
    }
  });

  for (const nodeId of mainServerCleanup.nodeIds.splice(0)) {
    await attempt(() => api.inventoryApi.deleteNode(nodeId, true));
  }

  if (errors.length) throw errors[0];
});

pmmTest(
  'PMM-T2936 - Verify an upgrade from 3.11.0 keeps every service connected and stores all credentials encrypted @fb-encryption',
  async ({ credentials, dockerHelper, encryptionHelper }) => {
    encryptionHelper.startServer(releasedImage, volume);

    let serverApi = await encryptionHelper.connectServer();
    const services = [
      await encryptionHelper.addMysqlTls(serverApi, psContainer, mysqlTlsUser),
      await encryptionHelper.addPostgresql(serverApi, postgresContainer, credentials.postgresContainer),
      await encryptionHelper.addMongodbTls(serverApi, mongoContainer, mongoTlsDir),
    ];

    await encryptionHelper.waitForExporters(serverApi, services);

    const keyChecksum = dockerHelper.fileChecksum(lifecycleServer, serverKeyPath);

    expect(
      encryptionHelper.plaintextSecrets(lifecycleServer).length,
      '3.11.0 must store secrets outside the pmm1$ format',
    ).toBeGreaterThan(0);

    encryptionHelper.startServer(targetImage, volume);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, services);
    await encryptionHelper.waitForMetrics(serverApi, services);

    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.backupStored)).toHaveLength(1);
    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.lost)).toEqual([]);
    expect(encryptionHelper.managedLogLines(lifecycleServer, 'cannot decrypt')).toEqual([]);
    expect(
      encryptionHelper.plaintextSecrets(lifecycleServer),
      'Every secret must be in pmm1$ format',
    ).toEqual([]);
    expect(encryptionHelper.keyCheck(lifecycleServer), 'The key check must be stored').not.toBe('');
    expect(dockerHelper.fileChecksum(lifecycleServer, serverKeyPath), 'The key file must not change').toBe(
      keyChecksum,
    );

    const backups = encryptionHelper.migrationBackups(lifecycleServer);

    expect(backups, 'One migration backup must be written').toHaveLength(1);
    expect(dockerHelper.fileMode(lifecycleServer, backups[0]), 'The backup must be owner-only').toBe('600');

    // Agent status saves re-encrypt their rows with a fresh nonce, so a second start is told by the migration alone.
    dockerHelper.supervisorctl('restart', 'pmm-managed', lifecycleServer);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, services);

    expect(encryptionHelper.migrationBackups(lifecycleServer), 'A restart must not migrate again').toEqual(
      backups,
    );
    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.backupStored)).toHaveLength(1);
    expect(encryptionHelper.plaintextSecrets(lifecycleServer)).toEqual([]);
  },
);

pmmTest(
  'PMM-T2937 - Verify credentials saved on a new server are stored encrypted and never written to the logs @fb-encryption',
  async ({
    addInstancePage,
    api,
    dockerHelper,
    editServicePage,
    encryptionHelper,
    grafanaHelper,
    page,
    storageLocationsPage,
  }) => {
    const mysqlName = `mysql_ui_encryption_${nameSuffix()}`;
    const locationName = `s3_ui_encryption_${nameSuffix()}`;

    expect(dockerHelper.fileMode('pmm-server', serverKeyPath), 'The key file must be owner-only').toBe('600');
    expect(encryptionHelper.keyCheck('pmm-server'), 'The key check must be stored').not.toBe('');

    await grafanaHelper.authorize();
    await page.goto(addInstancePage.url);
    await addInstancePage.fillRemoteDatabase('mysql', 'pmm-server', {
      host: psContainer,
      password: mysqlUser.password,
      port: '3306',
      serviceName: mysqlName,
      username: mysqlUser.username,
    });
    expect((await addInstancePage.addService()).status()).toEqual(200);

    const mysql = await api.inventoryApi.getServiceDetailsByPartialName(mysqlName);

    mainServerCleanup.nodeIds.push(mysql.node_id);
    await api.inventoryApi.waitForExporterRunning(mysql.service_id, exporters.mysql.type);
    await editServicePage.open(mysql.service_id);
    await editServicePage.editConnection({ password: mysqlUser.password, username: mysqlUser.username });
    expect((await editServicePage.saveChanges(mysql.service_id)).status()).toEqual(200);

    const mongo = await encryptionHelper.addMongodbTls(api, mongoContainer, mongoTlsDir);

    mainServerCleanup.nodeIds.push(mongo.nodeId);
    await encryptionHelper.waitForExporters(api, [mongo]);
    expect((await api.realTimeAnalyticsApi.startRealTimeAnalytics(mongo.serviceId)).status()).toEqual(200);
    mainServerCleanup.rtaServiceIds.push(mongo.serviceId);

    await storageLocationsPage.open();
    await storageLocationsPage.openAddLocationModal();
    await storageLocationsPage.fillS3Location(locationName, s3Config);
    mainServerCleanup.locationNames.push(locationName);
    await storageLocationsPage.buttons.addLocation.click();

    let locationId = '';

    await expect(async () => {
      locationId =
        (await api.backupsApi.getLocations()).find(({ name }) => name === locationName)?.location_id ?? '';
      expect(locationId, `Location ${locationName} must be saved`).not.toEqual('');
    }).toPass({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(storageLocationsPage.builders.row(locationName)).toBeVisible();
    await storageLocationsPage.openEditModal(locationName);
    await expect(storageLocationsPage.builders.textInput('accessKey')).toHaveValue(s3Config.access_key);

    const location = (await api.backupsApi.getLocations()).find(
      ({ location_id }) => location_id === locationId,
    );

    expect(location?.s3_config, 'The locations API must return the keys as entered').toEqual(s3Config);
    expect(encryptionHelper.plaintextSecrets('pmm-server'), 'Every secret must be in pmm1$ format').toEqual(
      [],
    );
    expect(
      encryptionHelper.logFilesContaining('pmm-server', [mysqlUser.password]),
      'No log may contain the MySQL password',
    ).toEqual([]);
  },
);

pmmTest(
  'PMM-T2938 - Verify PMM Server refuses to start with a missing or wrong encryption key and changes no stored credentials @fb-encryption',
  async ({ cliHelper, dockerHelper, encryptionHelper, postgresqlHelper }) => {
    const query = (sql: string) => postgresqlHelper.query(lifecycleServer, sql, 'pmm-managed');
    const restartManaged = () => encryptionHelper.restartManaged(lifecycleServer);

    encryptionHelper.startServer(targetImage, volume);

    let serverApi = await encryptionHelper.connectServer();
    const mysql = await encryptionHelper.addMysql(serverApi, psContainer, mysqlUser);

    await encryptionHelper.waitForExporters(serverApi, [mysql]);

    const fingerprint = encryptionHelper.secretsFingerprint(lifecycleServer);

    cliHelper.execute(`docker exec ${lifecycleServer} mv ${serverKeyPath} /srv/key.orig`).assertSuccess();
    await encryptionHelper.waitForRefusal(lifecycleServer, messages.keyMissing, restartManaged);
    expect(dockerHelper.fileExists(lifecycleServer, serverKeyPath), 'No key may be generated').toBe(false);

    cliHelper
      .execute(
        `docker exec ${lifecycleServer} sh -c 'pmm-encryption-rotation --generate-key > ${serverKeyPath}'`,
      )
      .assertSuccess();

    const mismatch = await encryptionHelper.waitForRefusal(
      lifecycleServer,
      messages.keyMismatch,
      restartManaged,
    );

    expect(mismatch, 'The refusal must name the agent').toContain(mysql.agentId);
    expect(mismatch, 'The refusal must name the key-loss value').toMatch(
      /PMM_ENCRYPTION_ACCEPT_KEY_LOSS=\d+/,
    );
    expect(encryptionHelper.secretsFingerprint(lifecycleServer), 'No stored credential may change').toBe(
      fingerprint,
    );

    cliHelper.execute(`docker exec ${lifecycleServer} mv /srv/key.orig ${serverKeyPath}`).assertSuccess();

    const username = query(`SELECT username FROM agents WHERE agent_id = '${mysql.agentId}'`);

    query(`UPDATE agents SET username = password WHERE agent_id = '${mysql.agentId}'`);
    expect(
      await encryptionHelper.waitForRefusal(lifecycleServer, messages.valueCorrupted, restartManaged),
    ).toContain(mysql.agentId);

    query(`UPDATE agents SET username = '${username}' WHERE agent_id = '${mysql.agentId}'`);
    dockerHelper.supervisorctl('restart', 'pmm-managed', lifecycleServer);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, [mysql]);
  },
);

pmmTest(
  'PMM-T2939 - Verify a server with a lost encryption key starts only when the administrator accepts the loss, and recovers when the old key returns @fb-encryption',
  async ({ cliHelper, credentials, encryptionHelper }) => {
    encryptionHelper.startServer(targetImage, volume);

    let serverApi = await encryptionHelper.connectServer();
    const services = [
      await encryptionHelper.addMysql(serverApi, psContainer, mysqlUser),
      await encryptionHelper.addPostgresql(serverApi, postgresContainer, credentials.postgresContainer),
    ];
    const locationId = await serverApi.backupsApi.addS3Location(
      `s3_lifecycle_${nameSuffix()}`,
      'Encryption lifecycle location',
      s3Config,
    );

    await encryptionHelper.waitForExporters(serverApi, services);
    cliHelper
      .execute(
        `docker exec ${lifecycleServer} sh -c 'cp ${serverKeyPath} /srv/key.lost && pmm-encryption-rotation --generate-key > ${serverKeyPath}'`,
      )
      .assertSuccess();

    const acceptValue = /PMM_ENCRYPTION_ACCEPT_KEY_LOSS=(\d+)/.exec(
      await encryptionHelper.waitForRefusal(lifecycleServer, messages.keyMismatch, () =>
        encryptionHelper.restartManaged(lifecycleServer),
      ),
    )?.[1];

    expect(acceptValue, 'The refusal must name the key-loss value').toBeDefined();
    await encryptionHelper.waitForRefusal(
      lifecycleServer,
      'PMM_ENCRYPTION_ACCEPT_KEY_LOSS=123 is ignored: it does not name the encryption key',
      () =>
        encryptionHelper.startServer(targetImage, volume, { env: { PMM_ENCRYPTION_ACCEPT_KEY_LOSS: '123' } }),
    );

    const backups = encryptionHelper.migrationBackups(lifecycleServer);
    const lostBefore = encryptionHelper.managedLogLines(lifecycleServer, messages.lost).length;

    encryptionHelper.startServer(targetImage, volume, {
      env: { PMM_ENCRYPTION_ACCEPT_KEY_LOSS: `${acceptValue}` },
    });
    serverApi = await encryptionHelper.connectServer();

    expect(
      encryptionHelper.migrationBackups(lifecycleServer),
      'A new migration backup must be written',
    ).toHaveLength(backups.length + 1);

    const lost = encryptionHelper.managedLogLines(lifecycleServer, messages.lost);

    expect(lost, 'The loss must be reported once').toHaveLength(lostBefore + 1);

    for (const { agentId } of services) {
      expect(lost.at(-1), 'The loss report must name the agent').toContain(agentId);
    }

    expect(lost.at(-1), 'The loss report must name the S3 location').toContain(
      `backup location ${locationId} s3_config`,
    );
    expect(
      encryptionHelper.managedLogLines(lifecycleServer, 'Restored the lost').at(-1),
      "PMM Server's own PostgreSQL agent must be restored",
    ).toContain("PMM Server's own PostgreSQL agent");

    // An exporter that cannot log in either stops or keeps running and reports its database as down.
    for (const { kind, name, serviceId } of services) {
      const selector = `${exporters[kind].metric}{service_name="${name}"}`;
      const since = await serverApi.prometheusApi.waitForServerTime();

      await expect
        .poll(
          async () =>
            !(await serverApi.inventoryApi.isExporterRunning(serviceId, exporters[kind].type)) ||
            (await serverApi.prometheusApi.instantQueryValue(
              `max(${selector} and (timestamp(${selector}) > ${since}))`,
            )) === 0,
          {
            intervals: [Timeouts.FIVE_SECONDS],
            message: `${name} must stop being monitored`,
            timeout: Timeouts.FIVE_MINUTES,
          },
        )
        .toBe(true);
    }

    await encryptionHelper.waitForMetrics(serverApi, [{ kind: 'postgresql', name: 'pmm-server-postgresql' }]);

    cliHelper.execute(`docker exec ${lifecycleServer} cp /srv/key.lost ${oldKeyPath}`).assertSuccess();
    encryptionHelper.startServer(targetImage, volume);
    serverApi = await encryptionHelper.connectServer();

    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.oldKeyUsed).length).toBeGreaterThan(0);
    await encryptionHelper.waitForExporters(serverApi, services);
    await encryptionHelper.waitForMetrics(serverApi, services);
  },
);

pmmTest(
  'PMM-T2940 - Verify key rotation re-encrypts every credential with an owner-only key and old keys are removed only after the key is saved @fb-encryption',
  async ({ credentials, dockerHelper, encryptionHelper }) => {
    encryptionHelper.startServer(releasedImage, volume);

    let serverApi = await encryptionHelper.connectServer();
    const services = [
      await encryptionHelper.addMysql(serverApi, psContainer, mysqlUser),
      await encryptionHelper.addPostgresql(serverApi, postgresContainer, credentials.postgresContainer),
    ];

    await encryptionHelper.waitForExporters(serverApi, services);
    encryptionHelper.startServer(targetImage, volume);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, services);

    expect(dockerHelper.fileMode(lifecycleServer, serverKeyPath), '3.11.0 left the key world-readable').toBe(
      '644',
    );

    const rotation = encryptionHelper.rotate(lifecycleServer);

    expect(rotation.code, rotation.stderr).toBe(0);

    const newKeyId = Number(/Added new primary encryption key (\d+)/.exec(rotation.stderr)?.[1]);

    expect(newKeyId, 'Rotation must name the new key').toBeGreaterThan(0);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, services);
    expect(
      dockerHelper.fileMode(lifecycleServer, serverKeyPath),
      'Rotation must make the key owner-only',
    ).toBe('600');
    expect(encryptionHelper.passwordKeyIds(lifecycleServer), 'Every password must use the new key').toEqual([
      newKeyId,
    ]);

    const keyChecksum = dockerHelper.fileChecksum(lifecycleServer, serverKeyPath);
    const refused = encryptionHelper.rotate(lifecycleServer, '--prune');

    expect(refused.code, refused.stderr).toBe(2);
    expect(refused.stderr).toContain('refusing to prune: it removes the keys that the migration backups');
    expect(dockerHelper.fileChecksum(lifecycleServer, serverKeyPath), 'A refused prune changes no key').toBe(
      keyChecksum,
    );

    const pruned = encryptionHelper.rotate(lifecycleServer, '--prune --migration-backup-key-saved');

    expect(pruned.code, pruned.stderr).toBe(0);
    expect(pruned.stderr).toMatch(/Removed \d+ retired encryption key\(s\) from the keyset/);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, services);
    expect(encryptionHelper.plaintextSecrets(lifecycleServer)).toEqual([]);
  },
);

pmmTest(
  'PMM-T2941 - Verify an upgrade repairs MySQL TLS monitoring broken by a key rotation before 3.9.1 @fb-encryption',
  async ({ cliHelper, dockerHelper, encryptionHelper }) => {
    // eslint-disable-next-line playwright/no-skipped-test -- percona/pmm-server:3.9.0 has no arm64 image.
    pmmTest.skip(legacyUnavailable, `${rotationBugImage} has no arm64 image`);

    const { cert } = cliHelper.readMysqlTlsCertificates(psContainer);

    encryptionHelper.startServer(rotationBugImage, volume, { platform: legacyPlatform });

    let serverApi = await encryptionHelper.connectServer();
    const mysql = await encryptionHelper.addMysqlTls(serverApi, psContainer, mysqlTlsUser);
    // The client certificate pmm-agent got from pmm-managed, as written for the exporter.
    const exporterCert = () =>
      dockerHelper.readFile(lifecycleServer, `/srv/pmm-agent/tmp/mysqld_exporter/${mysql.agentId}/tlsCert`);

    await encryptionHelper.waitForExporters(serverApi, [mysql]);
    await expect.poll(exporterCert, { timeout: Timeouts.TWO_MINUTES }).toBe(cert);
    expect(encryptionHelper.rotate(lifecycleServer).code, 'Rotation on 3.9.0 must complete').toBe(0);
    await encryptionHelper.connectServer();
    dockerHelper.supervisorctl('restart', 'pmm-agent', lifecycleServer);
    await expect
      .poll(exporterCert, {
        message: 'Rotation on 3.9.0 must hand the exporter a still-encrypted certificate (PMM-15188)',
        timeout: Timeouts.TWO_MINUTES,
      })
      .toMatch(/^(?!-----BEGIN CERTIFICATE-----)\S+/);
    expect(dockerHelper.fileExists(lifecycleServer, oldKeyPath), 'Rotation must leave the old key').toBe(
      true,
    );

    encryptionHelper.startServer(targetImage, volume, { platform: legacyPlatform });
    serverApi = await encryptionHelper.connectServer();
    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.oldKeyUsed).length).toBeGreaterThan(0);
    expect(encryptionHelper.managedLogLines(lifecycleServer, messages.lost)).toEqual([]);

    // PMM-15194 follow-up: a TLS agent that failed before the upgrade starts only once pmm-agent restarts.
    dockerHelper.supervisorctl('restart', 'pmm-agent', lifecycleServer);
    await expect
      .poll(exporterCert, {
        message: 'The upgrade must repair the certificate the exporter gets',
        timeout: Timeouts.TWO_MINUTES,
      })
      .toBe(cert);
    await encryptionHelper.waitForExporters(serverApi, [mysql]);
    await encryptionHelper.waitForMetrics(serverApi, [mysql]);
    expect(encryptionHelper.plaintextSecrets(lifecycleServer)).toEqual([]);
  },
);

pmmTest(
  'PMM-T2942 - Verify PMM Server still starts after an upgrade when two old key rotations left credentials no key can read @fb-encryption',
  async ({ encryptionHelper }) => {
    // eslint-disable-next-line playwright/no-skipped-test -- percona/pmm-server:3.9.0 has no arm64 image.
    pmmTest.skip(legacyUnavailable, `${rotationBugImage} has no arm64 image`);
    encryptionHelper.startServer(rotationBugImage, volume, { platform: legacyPlatform });

    let serverApi = await encryptionHelper.connectServer();
    const mysql = await encryptionHelper.addMysqlTls(serverApi, psContainer, mysqlTlsUser);

    await encryptionHelper.waitForExporters(serverApi, [mysql]);

    for (const rotation of [1, 2]) {
      expect(
        encryptionHelper.rotate(lifecycleServer).code,
        `Rotation ${rotation} on 3.9.0 must complete`,
      ).toBe(0);
    }

    encryptionHelper.startServer(targetImage, volume, { platform: legacyPlatform });
    serverApi = await encryptionHelper.connectServer();

    const lost = encryptionHelper.managedLogLines(lifecycleServer, messages.lost).at(-1);

    expect(lost, 'The loss report must name the agent').toContain(mysql.agentId);
    expect(lost, 'The loss report must name the old key path').toContain(oldKeyPath);

    await serverApi.inventoryApi.deleteNode(mysql.nodeId, true);

    const readded = await encryptionHelper.addMysqlTls(serverApi, psContainer, mysqlTlsUser);

    await encryptionHelper.waitForExporters(serverApi, [readded]);
    expect(encryptionHelper.plaintextSecrets(lifecycleServer)).toEqual([]);
  },
);

pmmTest(
  'PMM-T2943 - Verify an upgrade with the encryption key on a read-only mount writes the migration backup to the data directory @fb-encryption',
  async ({ cliHelper, encryptionHelper }) => {
    const options = {
      env: { PMM_ENCRYPTION_KEY_PATH: '/keys/pmm-encryption.key' },
      mounts: [`${readOnlyKeyDir}:/keys:ro`],
    };

    cliHelper
      .execute(
        `mkdir -p ${readOnlyKeyDir} && docker run --rm --entrypoint /usr/sbin/pmm-encryption-rotation ${targetImage} --generate-key > ${readOnlyKeyDir}/pmm-encryption.key && chmod 644 ${readOnlyKeyDir}/pmm-encryption.key`,
      )
      .assertSuccess();
    encryptionHelper.startServer(releasedImage, volume, options);

    let serverApi = await encryptionHelper.connectServer();
    const mysql = await encryptionHelper.addMysql(serverApi, psContainer, mysqlUser);

    await encryptionHelper.waitForExporters(serverApi, [mysql]);
    encryptionHelper.startServer(targetImage, volume, options);
    serverApi = await encryptionHelper.connectServer();
    await encryptionHelper.waitForExporters(serverApi, [mysql]);

    expect(encryptionHelper.migrationBackups(lifecycleServer), 'The backup must land in /srv').toHaveLength(
      1,
    );
    expect(
      cliHelper.execute(`docker exec ${lifecycleServer} ls /keys`).assertSuccess().stdout.trim(),
      'Nothing may be written next to a read-only key',
    ).toBe('pmm-encryption.key');
    expect(encryptionHelper.plaintextSecrets(lifecycleServer)).toEqual([]);
  },
);
