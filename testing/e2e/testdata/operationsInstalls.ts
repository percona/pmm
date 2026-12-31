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
