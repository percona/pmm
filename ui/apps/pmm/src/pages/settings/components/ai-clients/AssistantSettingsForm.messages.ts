export const Messages = {
  title: 'PMM Assistant',
  intro:
    'A chat panel in PMM that answers questions about your databases with the PMM tools of the open tab. It works with any OpenAI-compatible API, such as OpenAI, OpenRouter or a server of your own.',
  dataNotice:
    'Questions, and the PMM data needed to answer them, are sent to this provider. That data can include query texts and plans, table definitions, metrics, alerts, Advisor results, server configuration, names of services, nodes, databases, users and client hosts, the open page, and the texts of shared investigations.',
  costNotice:
    'Any signed-in user can use the model with this key. Limit the tokens per user below, and also set a spending limit at the provider.',
  needsMcp: 'The assistant shows only while the MCP endpoint above is on.',
  enabled: 'Turn on PMM Assistant for all users',
  baseUrl: 'Base URL',
  baseUrlHelp:
    'The part of the API address before /chat/completions. For example https://api.openai.com/v1 or http://ollama.example.com:11434/v1.',
  baseUrlInvalid: 'Enter an http or https URL.',
  model: 'Model',
  modelHelp: 'The model ID at the provider. The model has to support tools.',
  requiredWhenOn: 'Required to turn on the assistant.',
  reasoningEffort: 'Reasoning effort',
  reasoningEfforts: {
    default: 'Provider default',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
  },
  apiKey: 'API key',
  apiKeyHelp: 'Leave it empty for a server that needs no key.',
  apiKeyStored: 'A key is stored. Enter another one to replace it.',
  apiKeyWillBeRemoved:
    'The stored key belongs to the previous address and is removed when you save. Enter the key for this one.',
  removeKey: 'Remove key',
  keyRemoved: 'The API key was removed.',
  ticketUrl: 'Ticket address',
  ticketUrlHelp:
    'Optional. The address that opens the form for a new ticket, with {title}, {text} and {link} where PMM fills these in. For example, for Jira: https://jira.example.com/secure/CreateIssueDetails!init.jspa?pid=10000&issuetype=1&summary={title}&description={text} For ServiceNow: https://example.service-now.com/nav_to.do?uri=incident.do?sys_id=-1%26sysparm_query=short_description={title}^description={text}',
  ticketUrlInvalid:
    'Enter an http or https URL with {title} in it, without a user name or a password. Placeholders go after the host.',
  ticketUrlTooLong: (max: number) =>
    `Use at most ${max.toLocaleString('en')} characters.`,
  dailyTokenLimit: 'Tokens per user and day',
  dailyTokenLimitHelp:
    'Optional. The input and output tokens that one user can use per day, in UTC. Leave it empty for no limit.',
  dailyTokenLimitInvalid:
    'Enter a whole number without separators, such as 500000, or leave it empty.',
  enforceDailyTokenLimit: 'Refuse questions over the limit',
  enforceDailyTokenLimitHelp:
    'While this is off, PMM only tells users that they are over it.',
  usageLink: 'See the tokens and cost by day, user and model',
  save: 'Save',
  saved: 'PMM Assistant settings were saved.',
  test: 'Test connection',
  testing: 'Testing…',
  testSaveFirst: 'Save your changes to test them.',
  testOk: 'The model answered.',
  loadError: 'Could not load the PMM Assistant settings.',
  docsLink: 'Read the PMM Assistant documentation',
  docsUrl:
    'https://docs.percona.com/percona-monitoring-and-management/3/use/pmm-assistant.html',
};
