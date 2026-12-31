export const Messages = {
  copy: 'Copy as Markdown',
  copied: 'Copied',
  copyFailed: 'Could not copy',
  print: 'Print or save as PDF',
  printedBy: (user: string, time: string) => `Printed by ${user}, ${time}`,
  createTicket: 'Create ticket',
  ticketFailed:
    'PMM could not make the address of the ticket. A PMM administrator can check the ticket address in the settings of PMM Assistant.',
  // At the end of a text that is too long for an address.
  shortened: (link: string) => `Shortened. The rest is at ${link}`,
};
