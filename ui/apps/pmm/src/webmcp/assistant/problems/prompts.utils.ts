// The text comes from alert rules and databases: on one line and inside quotes, it reads as the name that it is.
export const quote = (text: string) =>
  `"${text.replace(/["\s]+/g, ' ').trim()}"`;

// Where a problem is, as the end of a phrase.
export const describePlace = ({
  serviceName,
  nodeName,
}: {
  serviceName?: string;
  nodeName?: string;
}) => {
  if (serviceName) {
    return ` on the service ${quote(serviceName)}`;
  }
  return nodeName ? ` on the node ${quote(nodeName)}` : '';
};
