import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import { ServiceType } from '@interfaces/inventory';
import { combinePhysicalDisks, deviceBandwidth, DiskLoadWindow } from '@helpers/diskLoad.helper';
import { getServerVersion, serverVersionBelow } from '@helpers/version.helper';
import { minPmmVersion } from '@helpers/versionGates';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorize();
});

pmmTest(
  'PMM-T2039 - Open the Node Summary Dashboard and verify Metrics are present and graphs are displayed @nightly  @dashboards @gssapi-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const { noDataMetrics } = dashboard.os.nodeSummary;

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.os.nodeSummary.url, {
        from: 'now-1h',
        nodeName: await api.haApi.getPmmServerNodeName(),
        to: 'now',
      }),
    );
    await dashboard.verifyMetricsPresent(dashboard.os.nodeSummary.metrics);
    // An HA PMM Server pod's node monitors no service: its PostgreSQL is registered on the pg-db pods' nodes.
    await dashboard.verifyAllPanelsHaveData(
      (await api.haApi.isEnabled()) ? [...noDataMetrics, 'Service Types', 'Services'] : noDataMetrics,
    );
  },
);

pmmTest(
  'PMM-T2299 - Open the Nodes Compare Dashboard and verify Metrics are present and graphs are displayed @nightly  @dashboards @gssapi-nightly',
  async ({ dashboard, page, urlHelper }) => {
    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.os.nodesCompare.url, {
        from: 'now-1h',
        refresh: '1m',
        to: 'now',
      }),
    );
    await dashboard.verifyMetricsPresent(dashboard.os.nodesCompare.metrics, undefined, true);
    await dashboard.verifyAllPanelsHaveData(dashboard.os.nodesCompare.noDataMetrics);
  },
);

pmmTest(
  'PMM-T418 + PMM-T419 - Verify the pt-summary on Node Summary dashboard @nightly  @dashboards @gssapi-nightly',
  async ({ api, dashboard, page }) => {
    // eslint-disable-next-line playwright/no-skipped-test -- System Summary asks for the dashboard's default node_id, pmm-server, which HA does not have (PMM-9884); followers' agents can't run it either (PMM-15684).
    pmmTest.skip(
      await api.haApi.isEnabled(),
      'System Summary requests node pmm-server, see PMM-9884 and PMM-15684',
    );

    await page.goto(dashboard.os.nodeSummary.url);
    await dashboard.loadAllPanels();
    await expect(dashboard.elements.summaryPanelText).toBeVisible({ timeout: Timeouts.ONE_MINUTE });
  },
);

pmmTest(
  'PMM-T1695 - Verify that user is able to filter OS / Node Compare dashboard by Node Name @nightly  @dashboards @gssapi-nightly',
  async ({ api, dashboard, page, urlHelper }) => {
    const mergedNodes = (await api.inventoryApi.getAllNodes()).filter(
      (node) => node.node_type === 'generic' || node.node_type === 'container',
    );
    const node1 = mergedNodes[0].node_name;
    const node2 = mergedNodes[1].node_name;

    await page.goto(
      urlHelper.buildUrlWithParameters(dashboard.os.nodesCompare.url, {
        from: 'now-5m',
        nodeName: node1,
        to: 'now',
      }),
    );
    await dashboard.waitForDashboardToLoad();
    await expect(dashboard.elements.panelHeaders).not.toHaveCount(0, { timeout: Timeouts.ONE_MINUTE });
    await expect(dashboard.elements.loadingBar).toHaveCount(0, { timeout: Timeouts.ONE_MINUTE });

    const initialNumOfPanels = await dashboard.elements.panelHeaders.filter({ visible: true }).count();

    await pmmTest.step(`Verify only ${node1} is compared`, async () => {
      await dashboard.elements.panelHeaders.first().click();
      await expect(dashboard.builders.panelByExactName(`${node2} - System Uptime`)).toBeHidden();
      await expect(dashboard.builders.panelByExactName(`${node1} - System Uptime`)).toBeVisible();
    });

    await dashboard.selectVariableValue('Node Name', node2);

    await expect
      .poll(() => dashboard.elements.panelHeaders.filter({ visible: true }).count(), {
        message: 'Number of panels should increase after adding another node for comparison',
        timeout: Timeouts.THIRTY_SECONDS,
      })
      .toBeGreaterThan(initialNumOfPanels);
    await expect(dashboard.builders.panelByExactName(`${node1} - System Uptime`)).toBeVisible();
    await expect(dashboard.builders.panelByExactName(`${node2} - System Uptime`)).toBeVisible();
  },
);

pmmTest(
  'Verify the Netstat: TCP panel shows new connections per second that rise during a burst and fall back afterwards, with resets and retransmits staying low @dashboards @os-dashboards',
  async ({ api, cliHelper, dashboard, page, urlHelper }) => {
    const { netstatTcp } = dashboard.os.networkDetails;
    const [activeOpens, passiveOpens] = netstatTcp.connectionOpens;
    const nodeName = await api.haApi.getPmmServerNodeName();

    const readRate = async (seriesName: string, column: 'Max' | 'Min') => {
      const value = dashboard.builders.legendValue(netstatTcp.name, seriesName, column);

      await expect(value, `${seriesName} ${column} is shown in ops/s`).toHaveText(netstatTcp.rateValue);

      return dashboard.getLegendNumber(netstatTcp.name, seriesName, column);
    };

    await pmmTest.step(
      'Open Network Details for the last 30 minutes and verify the Netstat: TCP legend',
      async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.networkDetails.url, {
            from: 'now-30m',
            nodeName,
            to: 'now',
          }),
        );
        await dashboard.verifyAllPanelsHaveData(dashboard.os.networkDetails.noDataMetrics);

        for (const series of netstatTcp.series) {
          await expect(dashboard.builders.legendSeries(netstatTcp.name, series)).toBeVisible();
        }
      },
    );

    const burstStart = Date.now();
    const burst = cliHelper.execute(netstatTcp.localBurst.command).assertSuccess();
    const burstEnd = Date.now();
    const burstRate = (netstatTcp.localBurst.connections * 1_000) / (burstEnd - burstStart);

    expect(burst.getStdOutLines().map((line) => line.trim())).toEqual([netstatTcp.localBurst.output]);
    // eslint-disable-next-line playwright/no-wait-for-timeout -- the case waits for the rates to settle; polling the dashboard would open connections of its own
    await page.waitForTimeout(Timeouts.TWO_MINUTES);

    await pmmTest.step(
      'Verify activeOpens and passiveOpens fall back to a few ops/s after the burst',
      async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.networkDetails.url, {
            from: String(burstEnd + Timeouts.THIRTY_SECONDS),
            nodeName,
            to: String(burstEnd + Timeouts.ONE_MINUTE + Timeouts.THIRTY_SECONDS),
          }),
        );
        await dashboard.loadAllPanels();

        for (const series of netstatTcp.connectionOpens) {
          expect(await readRate(series, 'Max'), `${series} after the burst`).toBeLessThan(
            netstatTcp.tensOfOpsFrom,
          );
        }
      },
    );

    await pmmTest.step(
      'Verify activeOpens and passiveOpens overlap at the burst rate during the burst',
      async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.networkDetails.url, {
            from: String(burstStart),
            nodeName,
            to: String(burstEnd + Timeouts.THIRTY_SECONDS),
          }),
        );
        await dashboard.loadAllPanels();

        const active = await readRate(activeOpens, 'Max');
        const passive = await readRate(passiveOpens, 'Max');

        for (const rate of [active, passive]) {
          expect(rate, `rate during a burst of ${burstRate.toFixed(1)} connections/s`).toBeGreaterThanOrEqual(
            burstRate / 2,
          );
          expect(rate).toBeLessThanOrEqual(burstRate * 2);
        }

        expect(
          Math.abs(active - passive),
          'loopback activeOpens and passiveOpens overlap',
        ).toBeLessThanOrEqual(Math.max(active, passive) / 5);
      },
    );

    await pmmTest.step(
      'Verify the last 30 minutes show per-second rates, not since-boot totals',
      async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.networkDetails.url, {
            from: 'now-30m',
            nodeName,
            to: 'now',
          }),
        );
        await dashboard.loadAllPanels();

        expect(await readRate(activeOpens, 'Min')).toBeLessThan(netstatTcp.tensOfOpsFrom);
        expect(await readRate(activeOpens, 'Max')).toBeGreaterThanOrEqual(netstatTcp.tensOfOpsFrom);

        for (const series of netstatTcp.connectionProblems) {
          expect(await readRate(series, 'Max'), `${series} Max`).toBeLessThan(netstatTcp.maxProblemRate);
        }
      },
    );
  },
);

pmmTest(
  'PMM-T2901 - System Summary shows the selected node @os-dashboards',
  async ({ api, dashboard, dockerHelper, page, urlHelper }) => {
    const { nodeSummary } = dashboard.os;
    const pxc = await dockerHelper.getFrameworkNode(api, '^pxc_node__1_');
    const arbiter = await dockerHelper.getFrameworkNode(api, '^rs103_');
    const valkey = await dockerHelper.getFrameworkNode(api, '^valkey-primary-1-svc$');
    const pmmServerNodeName = await api.haApi.getPmmServerNodeName();

    await pmmTest.step('Open Node Summary from a link that names only the PXC node', async () => {
      await page.goto(urlHelper.buildUrlWithParameters(nodeSummary.url, { nodeName: pxc.nodeName }));
      await expect(dashboard.elements.summaryFingerprint).toContainText(
        nodeSummary.systemSummaryHostname(pxc.hostname),
        { timeout: Timeouts.TWO_MINUTES },
      );
    });

    await pmmTest.step('Select the arbiter node', async () => {
      await dashboard.selectVariableValue('Node Name', arbiter.nodeName);
      await expect(dashboard.elements.summaryFingerprint).toContainText(
        nodeSummary.systemSummaryHostname(arbiter.hostname),
        { timeout: Timeouts.TWO_MINUTES },
      );
    });

    await pmmTest.step('Select pmm-server', async () => {
      await dashboard.selectVariableValue('Node Name', pmmServerNodeName);
      await expect(dashboard.elements.summaryFingerprint).toContainText(
        nodeSummary.systemSummaryHostname(dockerHelper.getContainerHostname('pmm-server')),
        { timeout: Timeouts.TWO_MINUTES },
      );
    });

    await pmmTest.step('Load Node Summary from a link that names the Valkey node', async () => {
      await page.goto(urlHelper.buildUrlWithParameters(nodeSummary.url, { nodeName: valkey.nodeName }));
      await expect(dashboard.elements.summaryFingerprint).toContainText(
        nodeSummary.systemSummaryHostname(valkey.hostname),
        { timeout: Timeouts.TWO_MINUTES },
      );
    });
  },
);

pmmTest.describe('Node Summary with a stopped PXC node', () => {
  const pxcNode = 3;
  let stoppedContainer = '';
  let writer = '';

  pmmTest.afterEach(async ({ pxcHelper }) => {
    if (!stoppedContainer) return;

    pxcHelper.startNode(stoppedContainer, pxcNode);

    try {
      await expect
        .poll(() => pxcHelper.getProxySqlWriterPort(stoppedContainer), {
          message: `ProxySQL should write to port ${writer} again`,
          timeout: Timeouts.FIVE_MINUTES,
        })
        .toEqual(writer);
    } finally {
      pxcHelper.restartWorkload(stoppedContainer);
    }
  });

  pmmTest(
    'PMM-T2903 - Services panels list every service with health @os-dashboards',
    async ({ api, dashboard, dockerHelper, page, pxcHelper, urlHelper }) => {
      const { nodeSummary } = dashboard.os;
      const { panelName: servicesPanel, statusColors } = nodeSummary.services;
      const typesPanel = nodeSummary.serviceTypes.panelName;
      const pxc = await dockerHelper.getFrameworkNode(api, `^pxc_node__${pxcNode}_`);
      const nodes = [
        pxc,
        await dockerHelper.getFrameworkNode(api, '^rs103_'),
        await dockerHelper.getFrameworkNode(api, '^valkey-primary-1-svc$'),
      ];
      const { services } = await api.inventoryApi.getServices();
      const pxcTypeRows = nodeSummary.expectedServiceTypeRows(services, pxc.service.node_id);
      const pxcUpRows = nodeSummary.expectedServiceRows(
        services,
        pxc.service.node_id,
        nodeSummary.services.up,
      );

      writer = pxcHelper.getProxySqlWriterPort(pxc.container);
      expect(writer).toMatch(/^\d+$/);
      expect(pxcTypeRows).toEqual([
        { Amount: '3', Type: 'MySQL' },
        { Amount: '1', Type: 'ProxySQL' },
      ]);

      await page.goto(
        urlHelper.buildUrlWithParameters(nodeSummary.url, {
          from: 'now-15m',
          nodeName: pxc.nodeName,
          to: 'now',
        }),
      );

      for (const node of nodes) {
        const expectedRows = nodeSummary.expectedServiceRows(
          services,
          node.service.node_id,
          nodeSummary.services.up,
        );

        await pmmTest.step(`Verify every service of ${node.nodeName} is UP in green`, async () => {
          await dashboard.selectVariableValue('Node Name', node.nodeName);
          await dashboard.verifyTableRowsAfterRefresh(
            typesPanel,
            'Type',
            nodeSummary.expectedServiceTypeRows(services, node.service.node_id),
            Timeouts.TWO_MINUTES,
          );
          await dashboard.verifyTableRowsAfterRefresh(
            servicesPanel,
            'Service',
            expectedRows,
            Timeouts.TWO_MINUTES,
          );

          for (let row = 0; row < expectedRows.length; row++) {
            await expect(dashboard.builders.tableCell(servicesPanel, row, 2)).toHaveCSS(
              'color',
              statusColors.UP,
            );
          }
        });
      }

      const downService = pxc.service.service_name;

      await pmmTest.step(`Stop PXC node ${pxcNode} and see its service DOWN in red, first`, async () => {
        stoppedContainer = pxc.container;
        pxcHelper.stopNode(pxc.container, pxcNode);
        await dashboard.selectVariableValue('Node Name', pxc.nodeName);
        await dashboard.verifyTableRowsAfterRefresh(
          servicesPanel,
          'Service',
          [
            { Service: downService, Status: nodeSummary.services.down, Type: 'MySQL' },
            ...pxcUpRows.filter(({ Service }) => Service !== downService),
          ],
          Timeouts.TWO_MINUTES,
          1,
        );
        await expect(dashboard.builders.tableCell(servicesPanel, 0, 2)).toHaveCSS('color', statusColors.DOWN);
        await expect(dashboard.builders.tableCell(servicesPanel, 1, 2)).toHaveCSS('color', statusColors.UP);
      });

      await dashboard.verifyTableRowsAfterRefresh(typesPanel, 'Type', pxcTypeRows, Timeouts.TWO_MINUTES);

      await pmmTest.step(`Start PXC node ${pxcNode} and see every service UP again`, async () => {
        pxcHelper.startNode(pxc.container, pxcNode);
        await dashboard.verifyTableRowsAfterRefresh(
          servicesPanel,
          'Service',
          pxcUpRows,
          Timeouts.FIVE_MINUTES,
        );
      });
    },
  );
});

pmmTest.describe('Node Summary disk panels under load', () => {
  const dmName = 'qa-pmm-15901';
  const backingFile = '/tmp/qa-pmm-15901-dm.img';
  let loopDevice = '';
  let mapped = false;

  pmmTest.afterEach(async ({ cliHelper }) => {
    if (mapped) cliHelper.execute(`sudo dmsetup remove ${dmName}`).assertSuccess();
    if (loopDevice) cliHelper.execute(`sudo losetup -d ${loopDevice}`).assertSuccess();

    cliHelper.execute(`sudo rm -f ${backingFile}`).assertSuccess();
  });

  pmmTest(
    'PMM-T2904 - Disk panels match the host @os-dashboards',
    async ({ api, cliHelper, dashboard, dockerHelper, page, urlHelper }) => {
      const { nodeSummary } = dashboard.os;
      const { panelName: operationsPanel, read, write } = nodeSummary.diskOperations;
      const pxc = await dockerHelper.getFrameworkNode(api, '^pxc_node__1_');
      const url = urlHelper.buildUrlWithParameters(nodeSummary.url, {
        from: 'now-15m',
        nodeName: pxc.nodeName,
        to: 'now',
      });

      await pmmTest.step('Open Node Summary for the PXC node and see the disk panels', async () => {
        await page.goto(url);
        await dashboard.loadAllPanels();
        await dashboard.verifyPanelsDisplayed(nodeSummary.diskPanels);
      });

      const { busyTime, dmDevice } = await pmmTest.step(
        'Map a device-mapper device over a loop device',
        async () => {
          cliHelper.execute(`sudo truncate -s 512M ${backingFile}`).assertSuccess();
          loopDevice = cliHelper
            .execute(`sudo losetup -f --show ${backingFile}`)
            .assertSuccess()
            .stdout.trim();
          cliHelper
            .execute(
              `sudo dmsetup create ${dmName} --table "0 $(sudo blockdev --getsz ${loopDevice}) linear ${loopDevice} 0"`,
            )
            .assertSuccess();
          mapped = true;

          const device = cliHelper
            .execute(`basename "$(readlink -f /dev/mapper/${dmName})"`)
            .assertSuccess()
            .stdout.trim();

          return {
            busyTime: `node_disk_io_time_seconds_total{node_name="${pxc.nodeName}",device="${device}"}`,
            dmDevice: device,
          };
        },
      );

      // increase() needs a sample from before the I/O, so PMM has to see the new device first.
      await expect
        .poll(() => api.prometheusApi.instantQueryValue(busyTime), {
          message: `PMM should list ${dmDevice}`,
          timeout: Timeouts.TWO_MINUTES,
        })
        .toBeDefined();

      await pmmTest.step(`Write and read through ${dmDevice}`, async () => {
        // More writes than reads, so a Write line drawn above the axis would sit above Read.
        cliHelper
          .execute(`sudo dd if=/dev/zero of=/dev/mapper/${dmName} bs=4k count=100000 oflag=direct`)
          .assertSuccess();
        cliHelper
          .execute(`sudo dd if=/dev/mapper/${dmName} of=/dev/null bs=4k count=20000 iflag=direct`)
          .assertSuccess();
      });

      await expect
        .poll(() => api.prometheusApi.instantQueryValue(`increase(${busyTime}[5m])`), {
          message: `PMM should have ${dmDevice}'s busy time`,
          timeout: Timeouts.TWO_MINUTES,
        })
        .toBeGreaterThan(0);

      await pmmTest.step('Reload and see Read above the axis and Write below it', async () => {
        await page.goto(url);
        await dashboard.loadAllPanels();
        await expect(dashboard.builders.panelLegendSeries(operationsPanel)).toHaveText([read, write]);
        expect(await dashboard.getSeriesMedianY(operationsPanel, read)).toBeLessThan(
          await dashboard.getSeriesMedianY(operationsPanel, write),
        );
      });

      await pmmTest.step(`See physical disks only in Disk IO Utilization, not ${dmDevice}`, async () => {
        const devices = (
          await dashboard.builders.panelLegendSeries(nodeSummary.diskUtilization).allInnerTexts()
        ).map((device) => device.trim());

        expect(devices).not.toHaveLength(0);
        expect(devices.filter((device) => /^(dm-|md)/.test(device))).toEqual([]);
      });

      await pmmTest.step(
        'See Disk Space equal to the real filesystems df lists, once per device',
        async () => {
          const sizes = new Map(
            cliHelper
              .execute(`docker exec ${pxc.container} df -B1 --output=source,fstype,size`)
              .assertSuccess()
              .getStdOutLines()
              .slice(1)
              .map((line) => line.trim().split(/\s+/))
              .filter(
                ([, fstype]) =>
                  !/^(rootfs|selinuxfs|autofs|rpc_pipefs|tmpfs|shm|overlay|squashfs)$/.test(fstype),
              )
              .map(([source, , size]) => [source, Number(size)]),
          );
          const totalBytes = [...sizes.values()].reduce((sum, size) => sum + size, 0);

          expect(sizes.size).toBeGreaterThan(0);
          await expect(dashboard.builders.panelContentByExactName(nodeSummary.diskSpace)).toHaveText(
            `${(totalBytes / 1_024 ** 3).toFixed(2)} GiB`,
          );
        },
      );
    },
  );
});

pmmTest.describe('Node Summary with a kernel file limit', () => {
  let originalFileMax = '';

  pmmTest.afterEach(async ({ cliHelper }) => {
    if (originalFileMax) cliHelper.execute(`sudo sysctl -w fs.file-max=${originalFileMax}`).assertSuccess();
  });

  pmmTest(
    'PMM-T2905 - File descriptors with no limit @os-dashboards',
    async ({ api, cliHelper, dashboard, page, urlHelper }) => {
      const { fileDescriptors, url } = dashboard.os.nodeSummary;
      const nodeName = await api.haApi.getPmmServerNodeName();

      originalFileMax = cliHelper.execute('cat /proc/sys/fs/file-max').assertSuccess().stdout.trim();

      const noLimitSince = await pmmTest.step('Remove the kernel file limit', async () => {
        cliHelper.execute(`sudo sysctl -w fs.file-max=${fileDescriptors.noLimit}`).assertSuccess();
        expect(cliHelper.execute('cat /proc/sys/fs/file-max').assertSuccess().stdout.trim()).toEqual(
          fileDescriptors.noLimit,
        );

        return String(Date.now());
      });

      // Each range starts at the change it checks, so a limit from before that change is not in it.
      await pmmTest.step('See only Allocated, with a non-zero value', async () => {
        await expect(async () => {
          await page.goto(urlHelper.buildUrlWithParameters(url, { from: noLimitSince, nodeName, to: 'now' }));
          await dashboard.loadAllPanels();
          await expect(dashboard.builders.panelLegendSeries(fileDescriptors.panelName)).toHaveText(
            [fileDescriptors.allocated],
            { timeout: Timeouts.FIVE_SECONDS },
          );
        }).toPass({ intervals: [Timeouts.THIRTY_SECONDS], timeout: Timeouts.FIVE_MINUTES });
        await expect(
          dashboard.builders.legendMaxValue(fileDescriptors.panelName, fileDescriptors.allocated),
        ).toHaveText(/^[1-9][\d.]* K$/);
      });

      await pmmTest.step(`Set a ${fileDescriptors.setLimit} file limit and see the Limit line`, async () => {
        const limitSince = String(Date.now());

        cliHelper.execute(`sudo sysctl -w fs.file-max=${fileDescriptors.setLimit}`).assertSuccess();
        await expect(async () => {
          await page.goto(urlHelper.buildUrlWithParameters(url, { from: limitSince, nodeName, to: 'now' }));
          await dashboard.loadAllPanels();
          await expect(dashboard.builders.panelLegendSeries(fileDescriptors.panelName)).toHaveText(
            [fileDescriptors.limit, fileDescriptors.allocated],
            { timeout: Timeouts.FIVE_SECONDS },
          );
          await expect(
            dashboard.builders.legendMaxValue(fileDescriptors.panelName, fileDescriptors.limit),
          ).toHaveText(fileDescriptors.limitValue, { timeout: Timeouts.FIVE_SECONDS });
        }).toPass({ intervals: [Timeouts.THIRTY_SECONDS], timeout: Timeouts.FIVE_MINUTES });
      });
    },
  );
});

pmmTest(
  'PMM-T2906 - All panels show data, new Disk panels included @os-dashboards',
  async ({ api, dashboard, page, urlHelper }) => {
    const { nodeSummary } = dashboard.os;

    await page.goto(
      urlHelper.buildUrlWithParameters(nodeSummary.url, {
        from: 'now-1h',
        nodeName: await api.haApi.getPmmServerNodeName(),
        to: 'now',
      }),
    );
    await dashboard.verifyMetricsPresent(nodeSummary.metrics);
    await expect(dashboard.builders.tableColumnHeaders(nodeSummary.services.panelName)).toHaveText(
      nodeSummary.services.columns,
    );
    await dashboard.verifyAllPanelsHaveData(nodeSummary.noDataMetrics);
  },
);

pmmTest.describe('Node Summary after re-registering a node', () => {
  let valkey: Awaited<ReturnType<DockerHelper['getFrameworkNode']>>;
  let registeredAgain = false;

  pmmTest.afterEach(async ({ cliHelper, credentials }) => {
    if (!registeredAgain) return;

    const { address, cluster, custom_labels, environment, port, service_name } = valkey.service;
    const labels = Object.entries(custom_labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(',');

    cliHelper.removeService(valkey.container, ServiceType.valkey, service_name);
    cliHelper
      .execute(
        `docker exec ${valkey.container} pmm-admin add valkey --service-name=${service_name} --cluster=${cluster} --custom-labels=${labels} --environment=${environment} --username=${credentials.valkey.username} --password=${credentials.valkey.password} --host=${address} --port=${port}`,
      )
      .assertSuccess();
  });

  pmmTest(
    'PMM-T2902 - System Summary after re-registering a node @os-dashboards',
    async ({ api, cliHelper, dashboard, dockerHelper, nodesPage, page, urlHelper }) => {
      const { nodeSummary } = dashboard.os;

      valkey = await dockerHelper.getFrameworkNode(api, '^valkey-primary-1-svc$');

      const summaryUrl = urlHelper.buildUrlWithParameters(nodeSummary.url, {
        from: 'now-1h',
        nodeName: valkey.nodeName,
        to: 'now',
      });

      await pmmTest.step('Open Node Summary for the Valkey node', async () => {
        await page.goto(summaryUrl);
        await expect(dashboard.elements.summaryFingerprint).toContainText(
          nodeSummary.systemSummaryHostname(valkey.hostname),
          { timeout: Timeouts.TWO_MINUTES },
        );
      });

      await pmmTest.step('Register the Valkey node again under the same name', async () => {
        const serverUrl = `https://admin:${encodeURIComponent(process.env.ADMIN_PASSWORD || 'admin')}@pmm-server:8443`;

        registeredAgain = true;

        const output = cliHelper
          .execute(
            `docker exec ${valkey.container} pmm-admin config --server-insecure-tls --server-url=${CliHelper.shellQuote(serverUrl)} --force ${dockerHelper.getContainerAddress(valkey.container)} container ${valkey.nodeName}`,
          )
          .assertSuccess();

        expect(output.stdout).toContain('Registered.');
      });

      await pmmTest.step('See one node with that name, under a new ID', async () => {
        const nodes = (await api.inventoryApi.getAllNodes()).filter(
          ({ node_name }) => node_name === valkey.nodeName,
        );

        expect(nodes).toHaveLength(1);
        expect(nodes[0].node_id).not.toEqual(valkey.service.node_id);
        await page.goto(nodesPage.url);
        await expect(nodesPage.builders.nodeRow(valkey.nodeName)).toHaveCount(1, {
          timeout: Timeouts.THIRTY_SECONDS,
        });
      });

      await pmmTest.step('See the Valkey node report in System Summary again', async () => {
        await expect(async () => {
          await page.goto(summaryUrl);
          await expect(dashboard.elements.summaryFingerprint).toContainText(
            nodeSummary.systemSummaryHostname(valkey.hostname),
            { timeout: Timeouts.THIRTY_SECONDS },
          );
        }).toPass({ intervals: [Timeouts.THIRTY_SECONDS], timeout: Timeouts.FIVE_MINUTES });
      });
    },
  );
});

pmmTest.describe('Disk I/O panels on a node with two disks', () => {
  pmmTest.describe.configure({ mode: 'serial', retries: 0, timeout: Timeouts.THIRTY_MINUTES });

  const disks = { a: '', b: '' };
  let load: DiskLoadWindow;
  let nodeName: string;
  let setupStarted = false;

  pmmTest.beforeAll(async ({ api, diskLoadHelper }) => {
    const { twoDisks } = diskLoadHelper.workDirs;
    const minVersion = minPmmVersion['PMM-T2944'];

    pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);
    // eslint-disable-next-line playwright/no-skipped-test -- the versionGate fixture skips only after this hook's 10-minute load.
    pmmTest.skip(
      serverVersionBelow(await getServerVersion(api.serverApi), minVersion),
      `Requires PMM Server ${minVersion}+`,
    );
    nodeName = await api.haApi.getPmmServerNodeName();
    setupStarted = true;
    diskLoadHelper.installTools();
    diskLoadHelper.makeWorkDir(twoDisks);

    const deviceB = diskLoadHelper.attachNbdDisk(twoDisks);
    const { jobs, prepare } = diskLoadHelper.twoDiskLoad(`${twoDisks}/a.dat`, deviceB);

    disks.a = diskLoadHelper.diskOf(twoDisks);
    disks.b = deviceB.replace('/dev/', '');
    diskLoadHelper.startAlignedLoad(twoDisks, jobs, prepare);
    await expect
      .poll(() => diskLoadHelper.loadStatus(twoDisks), {
        intervals: [Timeouts.THIRTY_SECONDS],
        message: 'fio and iostat on both disks end',
        timeout: Timeouts.TWENTY_MINUTES,
      })
      .not.toBe('running');
    expect(diskLoadHelper.loadStatus(twoDisks), 'every fio job on both disks exits 0').toBe('done');
    load = diskLoadHelper.readLoadWindow(twoDisks);

    for (const disk of [disks.a, disks.b]) {
      expect(load.iostat[disk]?.['r/s'], `${disk} reads per second`).toBeGreaterThan(0);
      expect(load.iostat[disk]?.['w/s'], `${disk} writes per second`).toBeGreaterThan(0);
    }
  });

  pmmTest.afterAll(async ({ diskLoadHelper }) => {
    if (!setupStarted) return;

    diskLoadHelper.stopLoad();
    diskLoadHelper.detachNbdDisk(diskLoadHelper.workDirs.twoDisks);
    diskLoadHelper.removeWorkDirs(diskLoadHelper.workDirs.twoDisks);
  });

  pmmTest(
    'PMM-T2944 - Verify Disk Details combines disks correctly on a host with two disks @os-dashboards',
    async ({ dashboard, page, urlHelper }) => {
      const { diskDetails } = dashboard.os;
      const { ioSize, latency, mergeRatio, operations, queueDepth, utilization } = diskDetails.multiDisk;
      const iostat = combinePhysicalDisks(load.iostat);

      await pmmTest.step('Verify iostat shows both disks with different latency and size', async () => {
        for (const column of ['r_await', 'w_await', 'rareq-sz', 'wareq-sz']) {
          expect(load.iostat[disks.b][column], `${column} of ${disks.a} and ${disks.b}`).not.toBe(
            load.iostat[disks.a][column],
          );
        }
      });

      await pmmTest.step('Open Disk Details at the end of the iostat window', async () => {
        await page.goto(urlHelper.buildUrlWithParameters(diskDetails.url, { ...load.range, nodeName }));
        await dashboard.loadAllPanels();
      });

      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(latency.name, latency.read, 'Mean'),
        iostat.readLatency,
        'Read latency',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(latency.name, latency.write, 'Mean'),
        iostat.writeLatency,
        'Write latency',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(ioSize.name, ioSize.read, 'Mean'),
        iostat.readSize,
        'Read size',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(ioSize.name, ioSize.write, 'Mean'),
        iostat.writeSize,
        'Write size',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(mergeRatio.name, mergeRatio.read, 'Mean'),
        iostat.readMergeRatio,
        'Read merge ratio',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(mergeRatio.name, mergeRatio.write, 'Mean'),
        iostat.writeMergeRatio,
        'Write merge ratio',
      );

      await dashboard.verifyDiskUtilization(
        dashboard.builders.legendValue(utilization.name, utilization.series, 'Mean'),
        iostat.maxUtilPercent,
        'Utilization',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(operations.name, operations.read, 'Mean'),
        iostat.readOps,
        'Read operations',
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(operations.name, operations.write, 'Mean'),
        iostat.writeOps,
        'Write operations',
      );
      await expect(
        dashboard.builders.legendValue(queueDepth(disks.a).name, queueDepth(disks.a).series, 'Mean'),
        `${disks.a} queue depth is a plain number, not bytes per second`,
      ).toHaveText(diskDetails.multiDisk.queueDepthValue);
    },
  );

  pmmTest(
    'PMM-T2945 - Verify Nodes Overview disk panels count reads and writes of every disk @os-dashboards',
    async ({ dashboard, page, urlHelper }) => {
      const { diskIo, url } = dashboard.os.nodesOverview;
      const iostat = combinePhysicalDisks(load.iostat);

      await pmmTest.step('Open Nodes Overview at the end of the iostat window', async () => {
        await page.goto(urlHelper.buildUrlWithParameters(url, { ...load.range, nodeName }));
        await dashboard.loadAllPanels();
      });

      for (const [panels, expected, description] of [
        [diskIo.bandwidth, iostat.bandwidth, 'read plus write bandwidth of both disks'],
        [diskIo.latency, iostat.latency, 'combined read and write latency'],
      ] as const) {
        await dashboard.verifyReadingNear(
          dashboard.builders.panelContentByExactName(panels.stat),
          expected,
          `${panels.stat}: ${description}`,
        );
        await dashboard.verifyReadingNear(
          dashboard.builders.legendValue(panels.top5, nodeName, 'Mean'),
          expected,
          `${panels.top5}: ${description}`,
        );
        await dashboard.verifyReadingNear(
          dashboard.builders.polystatValue(panels.polystat, nodeName),
          expected,
          `${panels.polystat}: ${description}`,
        );
      }

      await dashboard.verifyReadingNear(
        dashboard.builders.panelContentByExactName(diskIo.operations.stat),
        iostat.readOps + iostat.writeOps,
        `${diskIo.operations.stat}: reads plus writes of both disks`,
      );
    },
  );

  pmmTest(
    'PMM-T2947 - Verify MongoDB and PostgreSQL summary disk panels on a host with two disks @pmm-psmdb-sharding-integration',
    async ({ api, dashboard, page, urlHelper }) => {
      const { replSetSummary, routerSummary } = dashboard.mongo;
      const { diskLatency, url: postgresqlUrl } = dashboard.postgresql.postgresqlInstanceSummary;
      const iostat = combinePhysicalDisks(load.iostat);
      const replSetName = 'rs1';
      const memberNodes = (await api.inventoryApi.getAllServiceDetailsByRegex(`^${replSetName}\\d+_`)).map(
        (member) => member.node_name,
      );
      const mongos = await api.inventoryApi.getServiceDetailsByRegex('^mongos_');
      const mongodbSummaries = [
        {
          name: 'MongoDB ReplSet Summary',
          nodeNames: memberNodes,
          summary: replSetSummary,
          url: urlHelper.buildUrlWithParameters(replSetSummary.url, {
            ...load.range,
            cluster: mongos.cluster,
            replSetName,
          }),
        },
        {
          name: 'MongoDB Router Summary',
          nodeNames: [mongos.node_name, memberNodes[0]],
          summary: routerSummary,
          url: urlHelper.buildUrlWithParameters(routerSummary.url, {
            ...load.range,
            cluster: mongos.cluster,
            nodeName: [mongos.node_name, memberNodes[0]],
          }),
        },
      ];

      expect(memberNodes, `${replSetName} members`).toHaveLength(3);

      for (const { name, nodeNames, summary, url } of mongodbSummaries) {
        const { iops, read, utilization, write } = summary.diskIo;
        const gauges = dashboard.builders.panelContentByExactName(utilization);

        await pmmTest.step(`Open ${name} at the end of the iostat window`, async () => {
          await page.goto(url);
          await dashboard.loadAllPanels();
        });

        await expect(gauges, `one ${utilization} gauge per node`).toHaveCount(nodeNames.length);

        for (const gauge of await gauges.all()) {
          await dashboard.verifyDiskUtilization(gauge, iostat.maxUtilPercent, `${name} ${utilization}`);
        }

        for (const nodeName of nodeNames) {
          await dashboard.verifyReadingNear(
            dashboard.builders.statValue(iops, read(nodeName)),
            iostat.readOps,
            `${name} ${iops} ${read(nodeName)}`,
          );
          await dashboard.verifyReadingNear(
            dashboard.builders.statValue(iops, write(nodeName)),
            iostat.writeOps,
            `${name} ${iops} ${write(nodeName)}`,
          );
        }
      }

      await pmmTest.step('Open PostgreSQL Instance Summary at the end of the iostat window', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(postgresqlUrl, {
            ...load.range,
            serviceName: 'pmm-server-postgresql',
          }),
        );
        await dashboard.loadAllPanels();
      });

      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(diskLatency.name, diskLatency.read, 'Max'),
        iostat.readLatency,
        `${diskLatency.name} ${diskLatency.read}`,
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.legendValue(diskLatency.name, diskLatency.write, 'Max'),
        iostat.writeLatency,
        `${diskLatency.name} ${diskLatency.write}`,
      );
    },
  );
});

pmmTest.describe('Disk I/O panels on a node with LVM and software RAID', () => {
  pmmTest.describe.configure({ mode: 'serial', retries: 0, timeout: Timeouts.THIRTY_MINUTES });

  let disk: string;
  let load: DiskLoadWindow;
  let nodeName: string;
  let stacked: { members: string[]; name: string }[];
  let setupStarted = false;

  pmmTest.beforeAll(async ({ api, diskLoadHelper }) => {
    const { lvmAndRaid } = diskLoadHelper.workDirs;
    const minVersion = minPmmVersion['PMM-T2946'];

    pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);
    // eslint-disable-next-line playwright/no-skipped-test -- the versionGate fixture skips only after this hook's 10-minute load.
    pmmTest.skip(
      serverVersionBelow(await getServerVersion(api.serverApi), minVersion),
      `Requires PMM Server ${minVersion}+`,
    );
    nodeName = await api.haApi.getPmmServerNodeName();
    setupStarted = true;
    diskLoadHelper.installTools();

    const { lv, md } = diskLoadHelper.createLvmAndRaid(lvmAndRaid);

    disk = diskLoadHelper.diskOf(lvmAndRaid);
    stacked = [diskLoadHelper.kernelNames(lv), diskLoadHelper.kernelNames(md)];
    diskLoadHelper.startAlignedLoad(lvmAndRaid, diskLoadHelper.lvmAndRaidLoad(lv, md));
    await expect
      .poll(() => diskLoadHelper.loadStatus(lvmAndRaid), {
        intervals: [Timeouts.THIRTY_SECONDS],
        message: 'fio and iostat on the LVM volume and the RAID array end',
        timeout: Timeouts.TWENTY_MINUTES,
      })
      .not.toBe('running');
    expect(
      diskLoadHelper.loadStatus(lvmAndRaid),
      'every fio job on the LVM volume and the RAID array exits 0',
    ).toBe('done');
    load = diskLoadHelper.readLoadWindow(lvmAndRaid);
  });

  pmmTest.afterAll(async ({ diskLoadHelper }) => {
    if (!setupStarted) return;

    diskLoadHelper.stopLoad();
    diskLoadHelper.removeLvmAndRaid(diskLoadHelper.workDirs.lvmAndRaid);
    diskLoadHelper.removeWorkDirs(diskLoadHelper.workDirs.lvmAndRaid);
  });

  pmmTest(
    "PMM-T2946 - Verify node disk panels don't count LVM and software RAID I/O twice @os-dashboards",
    async ({ dashboard, page, urlHelper }) => {
      const { diskIo: overview } = dashboard.os.nodesOverview;
      const { diskIo: summary } = dashboard.os.nodeSummary;
      const iostat = combinePhysicalDisks(load.iostat);

      await pmmTest.step(
        'Verify iostat shows the LVM volume, the RAID array and the disks under them with similar I/O',
        async () => {
          for (const { members, name } of stacked) {
            const memberBandwidth = members.reduce(
              (total, member) => total + deviceBandwidth(load.iostat, member),
              0,
            );

            expect(deviceBandwidth(load.iostat, name), `${name} bandwidth`).toBeGreaterThan(0);
            expect(
              Math.abs(memberBandwidth - deviceBandwidth(load.iostat, name)) /
                deviceBandwidth(load.iostat, name),
              `${name} vs ${members.join(' + ')} bandwidth`,
            ).toBeLessThanOrEqual(0.05);
          }

          expect(iostat.devices, 'physical disks PMM collects').toContain(disk);
        },
      );

      await pmmTest.step('Open Nodes Overview at the end of the iostat window', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.nodesOverview.url, { ...load.range, nodeName }),
        );
        await dashboard.loadAllPanels();
      });

      await dashboard.verifyReadingNear(
        dashboard.builders.panelContentByExactName(overview.bandwidth.stat),
        iostat.bandwidth,
        `${overview.bandwidth.stat} of the physical disks`,
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.panelContentByExactName(overview.operations.stat),
        iostat.readOps + iostat.writeOps,
        `${overview.operations.stat} of the physical disks`,
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.panelContentByExactName(overview.load.stat),
        iostat.queue,
        `${overview.load.stat} of the physical disks`,
      );
      await dashboard.verifyReadingNear(
        dashboard.builders.polystatValue(overview.load.polystat, nodeName),
        iostat.queue,
        `${overview.load.polystat} of the physical disks`,
      );

      await pmmTest.step('Open Node Summary at the end of the iostat window', async () => {
        await page.goto(
          urlHelper.buildUrlWithParameters(dashboard.os.nodeSummary.url, { ...load.range, nodeName }),
        );
        await dashboard.loadAllPanels();
      });

      for (const [series, expected] of [
        [summary.load.read, iostat.readLoad],
        [summary.load.write, iostat.writeLoad],
        [summary.load.total, iostat.queue],
      ] as const) {
        await dashboard.verifyReadingNear(
          dashboard.builders.legendValue(summary.load.name, series, 'Mean'),
          expected,
          `${summary.load.name} ${series} of the physical disks`,
        );
      }

      for (const [series, expected] of [
        [summary.latency.read, iostat.readLatency],
        [summary.latency.write, iostat.writeLatency],
      ] as const) {
        await dashboard.verifyReadingNear(
          dashboard.builders.legendValue(summary.latency.name, series, 'Mean'),
          expected,
          `${summary.latency.name} ${series} of the physical disks`,
        );
      }

      await pmmTest.step('Open Home at the end of the iostat window', async () => {
        await page.goto(urlHelper.buildUrlWithParameters(dashboard.home.url, { ...load.range, nodeName }));
        await dashboard.loadAllPanels();
      });

      for (const panelName of dashboard.home.diskLatency.panels) {
        await expect(dashboard.builders.legendSeries(panelName, `${nodeName} ${disk}`)).toBeVisible();

        for (const series of await dashboard.builders.legendEntries(panelName).allInnerTexts()) {
          expect(
            series.trim(),
            `${panelName} series is labelled with node and device, not dm-* or md*`,
          ).toMatch(dashboard.home.diskLatency.series);
        }
      }
    },
  );
});
