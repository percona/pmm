export const Messages = {
  loading: 'Loading the app…',
  retry: 'Try again',
  loadFailedTitle: "This app can't be loaded",
  loadFailed:
    "The list of apps from PMM Extensions didn't load. Try again in a moment.",
  notFoundTitle: 'App not found',
  notFound: 'No app is available at this address.',
  disabledTitle: (label: string) => `${label} is disabled`,
  disabled:
    'An administrator disabled this app in PMM Extensions. Ask them to enable it.',
  blockedBy: (labels: string[]) =>
    `This app needs ${labels.join(', ')}, which ${labels.length === 1 ? 'is' : 'are'} disabled.`,
};
