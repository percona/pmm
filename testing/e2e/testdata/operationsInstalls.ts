import { OperationsInstallShape } from '@interfaces/operations';

interface OperationsAbortPoint {
  interrupts: string;
  label: 'installPackages' | 'verifyMongod';
  mongod?: string;
  steps: Record<string, string>;
}

interface OperationsInstallFormRefusal {
  error: string;
  input: 'adminPassword' | 'adminPasswordConfirmation' | 'adminUsername' | 'replicaSetName';
  value: string;
}

// In the order the form shows them: a password refused for its length also leaves its confirmation unmatched.
export const operationsInstallFormRefusals: OperationsInstallFormRefusal[] = [
  {
    error: 'Replica set name can use only letters, digits, - and _.',
    input: 'replicaSetName',
    value: 'rs 0',
  },
  { error: 'Replica set name can be at most 64 characters.', input: 'replicaSetName', value: 'r'.repeat(65) },
  {
    error: "pmm is PMM's monitoring user. Choose another administrator username.",
    input: 'adminUsername',
    value: 'pmm',
  },
  {
    error: 'Administrator username can use only letters, digits, ., _, @ and -, up to 64 characters.',
    input: 'adminUsername',
    value: 'om admin',
  },
  { error: 'Administrator password must be at least 8 characters.', input: 'adminPassword', value: 'short' },
  {
    error: 'The administrator passwords do not match.',
    input: 'adminPasswordConfirmation',
    value: 'another-password',
  },
];

export const operationsInstallShapes: Record<string, OperationsInstallShape> = {
  'one member': { members: 1, port: 27_017 },
  'three Rocky Linux members on a custom port': { members: 3, os: 'rocky', port: 27_019 },
};

// Where an abort catches an install: the step it interrupts, as the API and the page show it, and the node's mongod.
export const operationsAbortPoints: Record<string, OperationsAbortPoint> = {
  'once mongod runs': {
    interrupts: 'verify',
    label: 'verifyMongod',
    mongod: 'active',
    steps: { start_service: 'succeeded', verify: 'running' },
  },
  'while it installs packages': {
    interrupts: 'install_package',
    label: 'installPackages',
    steps: { install_package: 'running' },
  },
};

export const operationsInstallOses = ['rocky', 'ubuntu'];

export const operationsKeyFileRefusal = {
  error: '/etc/mongod.key already exists',
  failsAt: 'Checking the node',
};
