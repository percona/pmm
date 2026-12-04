import { type Template, TemplateCategory } from 'types/alert-templates.types';
import { getCategoryFilterOptions } from './AlertTemplates.utils';

const withCategory = (category: TemplateCategory) => ({ category }) as Template;

describe('getCategoryFilterOptions', () => {
  it('sorts categories by name with Unspecified last, and counts them', () => {
    const options = getCategoryFilterOptions([
      withCategory(TemplateCategory.UNSPECIFIED),
      withCategory(TemplateCategory.PMM),
      withCategory(TemplateCategory.MYSQL),
      withCategory(TemplateCategory.MYSQL),
      withCategory(TemplateCategory.MONGODB),
    ]);

    expect(options.map(({ label, count }) => [label, count])).toEqual([
      ['MongoDB', 1],
      ['MySQL', 2],
      ['PMM', 1],
      ['Unspecified', 1],
    ]);
  });
});
