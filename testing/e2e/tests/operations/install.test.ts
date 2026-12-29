import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import { expectedFault, operationsInstallFaults } from '@testdata/operationsFaults';
import {
  operationsAbortPoints,
  operationsInstallFormRefusals,
  operationsInstallOses,
  operationsInstallShapes,
  operationsKeyFileRefusal,
} from '@testdata/operationsInstalls';

const replicaSetPrefix = `e2e-install-${Date.now()}`;

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest.afterEach(async ({ operationsApi }) => {
  await operationsApi.abortInstalls(replicaSetPrefix);
});

for (const [fault, expected] of Object.entries(operationsInstallFaults)) {
  pmmTest(
    `PMM-T00008 - Verify an install on a fault node stops at the step the fault breaks and rolls back @operations | ${fault}`,
    async ({
      operationsAutomationsPage,
      operationsFaultNodes,
      operationsInstallPage,
      operationsNodesPage,
      page,
    }) => {
      const replicaSetName = `${replicaSetPrefix}-${fault}`;
      const node = operationsFaultNodes.find((faultNode) => faultNode.fault === fault);
      const nodeName = node?.nodeName ?? '';

      expect(node?.nodeId ?? '', `the ${fault} fault node runs, registered in PMM`).not.toBe('');

      await operationsInstallPage.open(node?.nodeId ?? '');
      await expect(operationsInstallPage.inputs.replicaSetName).toBeVisible();
      await expect(operationsInstallPage.elements.diskSpaceWarning).toHaveCount(0);
      await operationsInstallPage.install(replicaSetName);

      await pmmTest.step('Verify the install fails at its step and rolls back', async () => {
        await expect(
          operationsAutomationsPage.builders.installStatus(replicaSetName, 'Rolled back'),
        ).toBeVisible({
          timeout: Timeouts.FIVE_MINUTES,
        });
        await expect(
          operationsAutomationsPage.builders.failedStep(replicaSetName, expected.failsAt, expected.error),
        ).toBeVisible();
        await operationsAutomationsPage.builders.installReason(replicaSetName, 'Rolled back').hover();
        await expect(operationsAutomationsPage.elements.tooltip).toContainText(expected.error);
      });

      await pmmTest.step('Verify the node is free to install on again', async () => {
        await page.goto(operationsNodesPage.url);
        await expect(
          operationsNodesPage.builders.nodeText(nodeName, operationsNodesPage.noDatabase),
        ).toBeVisible();
        await expect(
          operationsNodesPage.builders.nodeText(nodeName, expectedFault(fault).automation),
        ).toBeVisible();
        await expect(operationsNodesPage.builders.installButton(nodeName)).toBeEnabled();
      });
    },
  );
}

for (const os of operationsInstallOses) {
  pmmTest.describe(`Abort an install on ${os}`, () => {
    // A retry would take what a failed rollback left behind as the state to go back to.
    pmmTest.describe.configure({ retries: 0 });
    pmmTest.use({ operationsInstallShape: { members: 1, os, port: 27_017 } });

    for (const [abortPoint, { interrupts, label, ...progress }] of Object.entries(operationsAbortPoints)) {
      pmmTest.describe(abortPoint, () => {
        const replicaSetName = `${replicaSetPrefix}-abort-${os}-${interrupts}`;

        pmmTest.afterEach(async ({ operationsApi, operationsHelper, operationsInstallTargets }) => {
          await operationsApi.abortInstalls(replicaSetName);
          await operationsHelper.removeReplicaSet(replicaSetName, operationsInstallTargets);
        });

        pmmTest(
          `PMM-T00009 - Verify aborting an install rolls back what it installed and leaves the node as it was @operations | ${os}, ${abortPoint}`,
          async ({
            operationsApi,
            operationsAutomationsPage,
            operationsHelper,
            operationsInstallPage,
            operationsInstallTarget,
            operationsNodesPage,
            page,
          }) => {
            const { nodeId, nodeName } = operationsInstallTarget;
            const [container] = await operationsHelper.containers([operationsInstallTarget]);
            const footprint = operationsHelper.installFootprint(container);

            expect(footprint.packages, 'the packages on the node before the install').not.toEqual([]);

            await operationsInstallPage.open(nodeId);
            await operationsInstallPage.install(replicaSetName);

            await pmmTest.step(`Abort the install ${abortPoint}`, async () => {
              await expect(operationsAutomationsPage.builders.abortButton(replicaSetName)).toBeVisible({
                timeout: Timeouts.ONE_MINUTE,
              });

              const { run_id: runId } = await operationsApi.install(replicaSetName);

              await expect(async () => {
                expect(
                  await operationsHelper.runProgress(replicaSetName, container),
                  `the install's steps on the node, its claim on the node, its run record and mongod`,
                ).toMatchObject({
                  ...progress,
                  claimedBy: runId,
                  record: expect.arrayContaining(['install-started']),
                });
                await expect(
                  operationsAutomationsPage.builders.installProgress(
                    replicaSetName,
                    operationsAutomationsPage.steps[label],
                  ),
                ).toBeVisible({ timeout: Timeouts.FIVE_SECONDS });
              }).toPass({ intervals: [Timeouts.ONE_SECOND], timeout: Timeouts.FIVE_MINUTES });
              await operationsAutomationsPage.builders.abortButton(replicaSetName).click();
              await operationsAutomationsPage.buttons.confirmAbort.click();
            });

            await pmmTest.step(
              'Verify the install stops mongod, removes its packages and its data, and rolls back',
              async () => {
                await expect(
                  operationsAutomationsPage.builders.installStatus(replicaSetName, 'Rolled back'),
                ).toBeVisible({
                  timeout: Timeouts.FIVE_MINUTES,
                });

                for (const rollbackStep of [
                  operationsAutomationsPage.steps.stopService,
                  operationsAutomationsPage.steps.removePackages,
                  operationsAutomationsPage.steps.removeData,
                ]) {
                  await expect(
                    operationsAutomationsPage.builders.installStep(replicaSetName, rollbackStep, 'Succeeded'),
                  ).toBeVisible();
                }
              },
            );

            await pmmTest.step(
              'Verify the node is as before the install and free to install on again',
              async () => {
                const after = operationsHelper.installFootprint(container);

                expect
                  .soft(after.repositories, 'the repository files, with their checksums or link targets')
                  .toEqual(footprint.repositories);
                expect
                  .soft(
                    operationsHelper.packageChanges(container, footprint.packages, after.packages),
                    'packages added, removed or changed, apart from those the install upgraded',
                  )
                  .toEqual([]);
                expect.soft(after.accounts, 'the mongod user and group').toEqual(footprint.accounts);
                expect
                  .soft(after.paths, 'the MongoDB paths, with their type, mode and owner')
                  .toEqual(footprint.paths);
                expect.soft(after.services, 'the mongod service').toEqual(footprint.services);
                await page.goto(operationsNodesPage.url);
                await expect(
                  operationsNodesPage.builders.nodeText(nodeName, operationsNodesPage.noDatabase),
                  'the scan PMM starts after the rollback finds the node empty',
                ).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
                await expect(operationsNodesPage.builders.installButton(nodeName)).toBeEnabled();
              },
            );
          },
        );
      });
    }
  });
}

pmmTest.describe('Install on a node that has its own keyFile', () => {
  const replicaSetName = `${replicaSetPrefix}-keyfile`;

  pmmTest.afterEach(
    async ({ operationsApi, operationsHelper, operationsInstallTarget, operationsInstallTargets }) => {
      const [container] = await operationsHelper.containers([operationsInstallTarget]);

      try {
        await operationsApi.abortInstalls(replicaSetName);
      } finally {
        operationsHelper.removeKeyFile(container);
      }

      await operationsHelper.removeReplicaSet(replicaSetName, operationsInstallTargets);
    },
  );

  pmmTest(
    'PMM-T00030 - Verify an install refuses a node that has its own /etc/mongod.key at its first step and leaves the file as it was @operations',
    async ({
      operationsAutomationsPage,
      operationsHelper,
      operationsInstallPage,
      operationsInstallTarget,
    }) => {
      const { nodeId } = operationsInstallTarget;
      const [container] = await operationsHelper.containers([operationsInstallTarget]);

      operationsHelper.createKeyFile(container);

      const keyFile = operationsHelper.keyFile(container);

      expect(keyFile, 'the file planted on the node').toHaveLength(2);

      await operationsInstallPage.open(nodeId);
      await operationsInstallPage.install(replicaSetName);

      await pmmTest.step(
        'Verify the install fails at its first step, saying why, and rolls back',
        async () => {
          await expect(
            operationsAutomationsPage.builders.installStatus(replicaSetName, 'Rolled back'),
          ).toBeVisible({
            timeout: Timeouts.FIVE_MINUTES,
          });
          await expect(
            operationsAutomationsPage.builders.failedStep(
              replicaSetName,
              operationsKeyFileRefusal.failsAt,
              operationsKeyFileRefusal.error,
            ),
          ).toBeVisible();
          await operationsAutomationsPage.builders.installReason(replicaSetName, 'Rolled back').hover();
          await expect(operationsAutomationsPage.elements.tooltip).toContainText(
            operationsKeyFileRefusal.error,
          );
        },
      );

      await pmmTest.step(
        'Verify the keyFile is as it was and the install left no claim on the node',
        async () => {
          expect
            .soft(
              operationsHelper.keyFile(container),
              'the type, mode, owner and checksum of /etc/mongod.key',
            )
            .toEqual(keyFile);
          expect
            .soft(
              operationsHelper.installState(container),
              'the run id the node is claimed by and the entries of its run record',
            )
            .toMatchObject({ claimedBy: '', record: [] });
        },
      );
    },
  );
});

pmmTest(
  'PMM-T00010 - Verify the install wizard refuses nodes of different Linux distributions before Configure, naming each node @operations',
  async ({ operationsInstallPage, operationsMixedOsTargets, page }) => {
    const mismatch = operationsInstallPage.builders.selectionBlocker(
      operationsInstallPage.selectionBlockers.mixedDistributions,
    );

    await page.goto(
      operationsInstallPage.selectionUrl(...operationsMixedOsTargets.map(({ nodeId }) => nodeId)),
    );
    await expect(mismatch).toBeVisible();

    for (const { nodeName } of operationsMixedOsTargets) {
      await expect(mismatch).toContainText(operationsInstallPage.nodeInMessage(nodeName));
    }

    await expect(operationsInstallPage.buttons.configure).toBeDisabled();
  },
);

pmmTest(
  "PMM-T00024 - Verify the install wizard refuses a node whose last scan could not reach Percona's repository, and says so @operations",
  async ({ operationsFaultNodes, operationsInstallPage, page }) => {
    const node = operationsFaultNodes.find((faultNode) => faultNode.fault === 'no-repo');
    const { notReady } = expectedFault('no-repo');

    expect(node?.nodeId ?? '', 'the no-repo fault node runs, registered in PMM').not.toBe('');
    expect(notReady, 'what the no-repo fault node reads as').toBeDefined();

    await page.goto(operationsInstallPage.selectionUrl(node?.nodeId ?? ''));
    await expect(
      operationsInstallPage.builders.selectionBlocker(operationsInstallPage.selectionBlockers.oneNodeBlocked),
    ).toBeVisible();
    await expect(
      operationsInstallPage.builders.nodeReadiness(node?.nodeName ?? '', notReady ?? /^$/),
    ).toBeVisible();
    await expect(operationsInstallPage.buttons.configure).toBeDisabled();
  },
);

pmmTest(
  'PMM-T00025 - Verify the install wizard holds Review on a node short of space at the default data path until another data path is chosen @operations',
  async ({ operationsFaultNodes, operationsInstallPage }) => {
    const node = operationsFaultNodes.find((faultNode) => faultNode.fault === 'low-disk');

    expect(node?.nodeId ?? '', 'the low-disk fault node runs, registered in PMM').not.toBe('');

    await operationsInstallPage.open(node?.nodeId ?? '');
    await operationsInstallPage.inputs.replicaSetName.fill(`${replicaSetPrefix}-low-disk`);

    await pmmTest.step('Verify the wizard names the node short of space and holds Review', async () => {
      await expect(operationsInstallPage.elements.diskSpaceWarning).toContainText(
        operationsInstallPage.nodeInMessage(String(node?.nodeName)),
      );
      await expect(operationsInstallPage.elements.diskSpaceBlocker).toContainText(
        operationsInstallPage.nodeInMessage(String(node?.nodeName)),
      );
      await expect(operationsInstallPage.buttons.review).toBeDisabled();
    });

    await pmmTest.step('Verify another data path releases Review', async () => {
      await operationsInstallPage.inputs.dataPath.fill('/data/mongo');
      await expect(operationsInstallPage.elements.diskSpaceWarning).toHaveCount(0);
      await expect(operationsInstallPage.buttons.review).toBeEnabled({ timeout: Timeouts.THIRTY_SECONDS });
    });
  },
);

pmmTest(
  'PMM-T00026 - Verify the install wizard refuses a replica set name already used in the same environment and cluster, and holds Review until it is changed @operations',
  async ({ api, operationsInstallPage, operationsSpareTarget, operationsStack }) => {
    const [replicaSet] = operationsStack.clusters.filter((cluster) => cluster.kind === 'replicaset');

    expect(replicaSet, 'the stack has a replica set').toBeDefined();

    const service = await api.inventoryApi.getServiceById(replicaSet.members[0].serviceId);

    await operationsInstallPage.open(operationsSpareTarget.nodeId);
    await operationsInstallPage.inputs.environment.fill(service.environment);
    await operationsInstallPage.inputs.cluster.fill(service.cluster);

    await pmmTest.step(
      `Verify ${service.replication_set} is refused, naming the service that uses it`,
      async () => {
        await operationsInstallPage.inputs.replicaSetName.fill(service.replication_set);
        await expect(operationsInstallPage.inputs.replicaSetName).toHaveAccessibleDescription(
          operationsInstallPage.nameInUse(
            service.replication_set,
            replicaSet.members
              .filter((member) => member.replicaSet === service.replication_set)
              .map(({ serviceName }) => serviceName),
          ),
          { timeout: Timeouts.THIRTY_SECONDS },
        );
        await expect(operationsInstallPage.buttons.review).toBeDisabled();
      },
    );

    await pmmTest.step('Verify a free name releases Review', async () => {
      await operationsInstallPage.inputs.replicaSetName.fill(`${replicaSetPrefix}-free`);
      await expect(operationsInstallPage.inputs.replicaSetName).toHaveAttribute('aria-invalid', 'false');
      await expect(operationsInstallPage.buttons.review).toBeEnabled({ timeout: Timeouts.THIRTY_SECONDS });
    });
  },
);

pmmTest(
  "PMM-T00011 - Verify the install form refuses a bad replica set name, PMM's monitoring user and a short or unmatched password, and holds Review until each is fixed @operations",
  async ({ operationsInstallPage, operationsSpareTarget }) => {
    const password = 'e2e-install-form-password';
    const accepted = {
      adminPassword: password,
      adminPasswordConfirmation: password,
      adminUsername: 'om_admin',
      replicaSetName: 'rs0',
    };

    await operationsInstallPage.open(operationsSpareTarget.nodeId);

    await pmmTest.step('Fill the form with values it accepts, entering the password', async () => {
      await operationsInstallPage.inputs.passwordMode.click();
      await operationsInstallPage.buttons.enterPassword.click();

      for (const input of Object.keys(accepted) as (keyof typeof accepted)[]) {
        await operationsInstallPage.inputs[input].fill(accepted[input]);
      }

      await expect(operationsInstallPage.buttons.review).toBeEnabled();
    });

    for (const { error, input, value } of operationsInstallFormRefusals) {
      await pmmTest.step(`Verify the form refuses it: ${error}`, async () => {
        const field = operationsInstallPage.inputs[input];

        await field.fill(value);
        await expect(field).toHaveAccessibleDescription(error);
        await expect(field).toHaveAttribute('aria-invalid', 'true');
        await expect(operationsInstallPage.buttons.review).toBeDisabled();
        await field.fill(accepted[input]);
        await expect(field).toHaveAttribute('aria-invalid', 'false');
        await expect(operationsInstallPage.buttons.review).toBeEnabled();
      });
    }

    await pmmTest.step(
      'Review the form, which lists what was entered, and go back to it unchanged',
      async () => {
        const {
          administrator,
          cluster,
          password: passwordRow,
          replicaSet,
        } = operationsInstallPage.reviewSettings;

        await operationsInstallPage.buttons.review.click();

        for (const [setting, value] of [
          [replicaSet, accepted.replicaSetName],
          [cluster, accepted.replicaSetName],
          [administrator, accepted.adminUsername],
          [passwordRow, operationsInstallPage.passwordEntered],
        ]) {
          await expect(operationsInstallPage.builders.reviewValue(setting, value)).toBeVisible();
        }

        await operationsInstallPage.buttons.back.click();
        await expect(operationsInstallPage.inputs.replicaSetName).toHaveValue(accepted.replicaSetName);
      },
    );
  },
);

pmmTest(
  'PMM-T00012 - Verify the install wizard holds Configure on nodes it cannot install, saying why, and sends an empty selection back to Nodes @operations',
  async ({
    operationsFaultNodes,
    operationsInstallPage,
    operationsNodesPage,
    operationsSpareTarget,
    page,
  }) => {
    const blocked = operationsFaultNodes.find(({ fault }) => fault === 'mongod-present');
    const blockedNodeId = String(blocked?.nodeId ?? '');

    expect(blockedNodeId, 'the mongod-present fault node runs, registered in PMM').not.toBe('');

    await pmmTest.step(
      'Verify a node that is not a target and a second node cannot be configured',
      async () => {
        await page.goto(operationsInstallPage.selectionUrl(blockedNodeId, operationsSpareTarget.nodeId));
        await expect(
          operationsInstallPage.builders.nodeReadiness(String(blocked?.nodeName), 'Not a target'),
        ).toBeVisible();
        await expect(
          operationsInstallPage.builders.nodeReadiness(operationsSpareTarget.nodeName, 'Ready'),
        ).toBeVisible();
        await expect(operationsInstallPage.buttons.configure).toBeDisabled();

        for (const blocker of [
          operationsInstallPage.selectionBlockers.nodeCount(2),
          operationsInstallPage.selectionBlockers.oneNodeBlocked,
        ]) {
          await expect(operationsInstallPage.builders.selectionBlocker(blocker)).toBeVisible();
        }
      },
    );

    await pmmTest.step('Verify an empty selection sends the reader back to Nodes', async () => {
      await page.goto(operationsInstallPage.url);
      await expect(operationsInstallPage.elements.noNodesSelected).toBeVisible();
      await operationsInstallPage.buttons.backToNodes.click();
      await expect(operationsNodesPage.elements.title).toBeVisible();
    });
  },
);

for (const [shape, installShape] of Object.entries(operationsInstallShapes)) {
  const { members, port } = installShape;

  pmmTest.describe(`Install with ${shape}`, () => {
    const replicaSetName = `${replicaSetPrefix}-${members}-members`;

    pmmTest.use({ operationsInstallShape: installShape });

    pmmTest.afterEach(async ({ operationsApi, operationsHelper, operationsInstallTargets }) => {
      await operationsApi.abortInstalls(replicaSetName);

      const hosts = await operationsHelper.removeReplicaSet(replicaSetName, operationsInstallTargets);

      expect(
        hosts.flatMap((host) => host.unregistered_mongods ?? []),
        'no mongod is left running on the install targets',
      ).toHaveLength(0);
      expect(
        hosts.map((host) => host.automation_eligible),
        'every install target can take an install again',
      ).not.toContain(false);
    });

    pmmTest(
      `PMM-T00027 - Verify an install on empty nodes succeeds, PMM monitors every member on its port and Fleet shows each in its member state @operations | ${shape}`,
      async ({
        api,
        mongoDbHelper,
        operationsApi,
        operationsAutomationsPage,
        operationsFleetPage,
        operationsHelper,
        operationsInstallPage,
        operationsInstallTargets,
        page,
      }) => {
        pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);

        const replicaSetType = operationsFleetPage.clusterTypeLabels.replicaset;
        const memberHosts = operationsInstallTargets.map(({ nodeName }) => `${nodeName}:${port}`);
        let memberStates: Record<string, string> = {};

        await operationsInstallPage.open(...operationsInstallTargets.map(({ nodeId }) => nodeId));

        const administrator = await operationsInstallPage.install(replicaSetName, port);

        expect(administrator.password, 'the generated administrator password').not.toBe('');

        await pmmTest.step('Verify the install succeeds', async () => {
          await expect(
            operationsAutomationsPage.builders.installStatus(replicaSetName, 'Succeeded'),
          ).toBeVisible({
            timeout: Timeouts.TEN_MINUTES,
          });
          await expect(operationsAutomationsPage.builders.installedSummary(replicaSetName)).toBeVisible();
        });

        await pmmTest.step('Verify PMM monitors every member on the install port', async () => {
          await expect
            .poll(
              async () =>
                (await api.inventoryApi.getServices()).services
                  .filter((service) => service.replication_set === replicaSetName)
                  .map((service) => `${service.service_name}:${service.port}`)
                  .sort(),
              { message: `services PMM registered for ${replicaSetName}`, timeout: Timeouts.FIVE_MINUTES },
            )
            .toEqual(operationsInstallTargets.map(({ nodeName }) => `${nodeName}-mongod:${port}`).sort());
        });

        await pmmTest.step(
          'Verify the administrator sees one primary and every other member secondary',
          async () => {
            await expect(async () => {
              memberStates = mongoDbHelper.getMemberStatesFromNode(
                (await operationsHelper.containers(operationsInstallTargets.slice(0, 1)))[0],
                memberHosts[0],
                administrator.username,
                administrator.password,
              );
              expect(Object.keys(memberStates).sort(), 'members of the replica set').toEqual(
                [...memberHosts].sort(),
              );
              expect(Object.values(memberStates).sort(), 'member states').toEqual([
                'PRIMARY',
                ...Array.from({ length: members - 1 }, () => 'SECONDARY'),
              ]);
            }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
          },
        );

        await pmmTest.step(
          'Verify Fleet shows the replica set healthy and each member in its state',
          async () => {
            await page.goto(operationsFleetPage.url);
            await operationsFleetPage.buttons.expandAll.click();
            await expect(
              operationsFleetPage.builders.clusterCell(
                replicaSetName,
                replicaSetType,
                operationsFleetPage.statusLabels.healthy,
              ),
            ).toBeVisible();
            await expect(
              operationsFleetPage.builders.clusterCell(
                replicaSetName,
                replicaSetType,
                `${members}/${members}`,
              ),
            ).toBeVisible();

            for (const { nodeName } of operationsInstallTargets) {
              await expect(
                operationsFleetPage.builders.memberCell(
                  `${nodeName}-mongod`,
                  memberStates[`${nodeName}:${port}`],
                ),
              ).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
            }
          },
        );

        await pmmTest.step('Remove the replica set from its nodes and from PMM', async () => {
          await operationsHelper.removeReplicaSet(replicaSetName, operationsInstallTargets);
        });

        await pmmTest.step(
          'Verify the install still reads as succeeded once its services are gone',
          async () => {
            expect(
              await operationsApi.unconfirmedInstalls(replicaSetName),
              'installs still confirming their monitoring',
            ).toHaveLength(0);
            await page.goto(operationsAutomationsPage.url);
            await expect(
              operationsAutomationsPage.builders.installStatus(replicaSetName, 'Succeeded'),
            ).toBeVisible();
          },
        );
      },
    );
  });
}
