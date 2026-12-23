interface OperationsFaultExpectation {
  automation: 'Needs attention' | 'Not a target' | 'Ready';
  scanError?: string;
  scanFails?: 'node' | 'service';
  serviceStatus?: 'Down' | 'Up';
}

interface OperationsInstallFaultExpectation {
  diskWarnings: number;
  error: string;
  failsAt: string;
}

// What each fault node shows once a scan has run, keyed by the fault its operations_e2e_fault label names.
export const operationsFaults: Record<string, OperationsFaultExpectation> = {
  crash: { automation: 'Needs attention', scanError: 'Scan crashed', scanFails: 'node' },
  'db-auth': { automation: 'Not a target', serviceStatus: 'Up' },
  'db-down': {
    automation: 'Not a target',
    scanError: 'Database unreachable',
    scanFails: 'service',
    serviceStatus: 'Down',
  },
  hang: { automation: 'Needs attention', scanError: 'Scan timed out', scanFails: 'node' },
  'low-disk': { automation: 'Ready' },
  'mongod-present': { automation: 'Not a target' },
  'no-pypi': { automation: 'Needs attention', scanError: 'Environment setup failed', scanFails: 'node' },
  'no-python': { automation: 'Needs attention', scanError: 'Environment setup failed', scanFails: 'node' },
  'no-repo': { automation: 'Ready' },
  'port-busy': { automation: 'Ready' },
  silent: { automation: 'Needs attention', scanError: 'Scan reported nothing', scanFails: 'node' },
};

export const expectedFault = (fault: string): OperationsFaultExpectation => {
  const expected = operationsFaults[fault];

  if (!expected) throw new Error(`No expectation for the fault node ${fault}: add it to operationsFaults`);

  return expected;
};

// Where an install on each install fault node stops, keyed by its fault.
export const operationsInstallFaults: Record<string, OperationsInstallFaultExpectation> = {
  'low-disk': { diskWarnings: 1, error: 'needs at least 5 GiB free', failsAt: 'Checking the node' },
  'no-repo': { diskWarnings: 0, error: 'repo.percona.com', failsAt: 'Configuring the Percona repository' },
  'port-busy': { diskWarnings: 0, error: 'port 27017 is already in use', failsAt: 'Checking the node' },
};
