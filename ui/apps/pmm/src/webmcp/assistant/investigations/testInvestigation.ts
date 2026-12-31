import type { Investigation } from 'types/assistant.types';

// A saved investigation, for the tests.
export const INVESTIGATION: Investigation = {
  investigationId: 'i1',
  title: 'Slow orders on db1',
  status: 'open',
  summary: 'The join takes **2.3 s**.',
  rootCause: 'No index on `orders.customer_id`.',
  fix: '```sql\nALTER TABLE orders ADD INDEX (customer_id);\n```',
  timeline: [],
  confidence: '',
  confidenceReason: '',
  serviceNames: ['db1'],
  alertRuleUids: [],
  ticketId: '',
  ticketUrl: '',
  author: 'admin',
  isAuthor: true,
  shared: false,
  shareable: true,
  beyondAccess: false,
  canDelete: true,
  drafted: true,
  conversationId: 'c1',
  createdAt: '2026-12-30T14:00:00Z',
  updatedAt: '2026-12-30T14:10:00Z',
};
