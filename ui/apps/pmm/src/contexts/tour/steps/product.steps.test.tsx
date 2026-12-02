import { TEST_USER_ADMIN } from 'utils/testStubs';
import { getProductTourSteps } from './product.steps';

describe('getProductTourSteps', () => {
  it('highlights Apps, Inventory and Backups in the management tip', () => {
    const step = getProductTourSteps(TEST_USER_ADMIN).find(
      ({ selector }) =>
        selector === '[data-testid="navitem-inventory-list-item"]'
    );

    expect(step?.highlightedSelectors).toEqual([
      '[data-testid="navitem-apps-list-item"]',
      '[data-testid="navitem-inventory-list-item"]',
      '[data-testid="navitem-backups-list-item"]',
    ]);
  });
});
