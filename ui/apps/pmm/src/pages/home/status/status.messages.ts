export const Messages = {
  title: 'Status',
  critical: 'Critical and errors',
  warnings: 'Warnings',
  notices: 'Notices',
  services: 'Services reporting',
  unknown: 'Unknown',
  // The list of problems was cut before all of them were counted.
  atLeast: (count: number) => `${count}+`,
  partial: (sources: string[]) => `Not fully checked: ${sources.join(', ')}.`,
};
