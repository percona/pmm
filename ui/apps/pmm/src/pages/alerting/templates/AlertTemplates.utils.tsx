import type { FilterOption } from 'components/filter-select';
import { type Template, TemplateCategory } from 'types/alert-templates.types';
import {
  TEMPLATE_CATEGORY_ICON,
  TEMPLATE_CATEGORY_MAP,
} from './AlertTemplates.constants';

// One option per category that has templates, by name with Unspecified last, with its icon and count.
export const getCategoryFilterOptions = (
  templates: Template[]
): FilterOption[] => {
  const counts = new Map<TemplateCategory, number>();
  templates.forEach(({ category }) =>
    counts.set(category, (counts.get(category) ?? 0) + 1)
  );

  return [...counts.entries()]
    .map(([category, count]) => {
      const Icon = TEMPLATE_CATEGORY_ICON[category];
      return {
        value: category,
        label: TEMPLATE_CATEGORY_MAP[category] ?? category,
        icon: Icon ? (
          <Icon fontSize="small" sx={{ color: 'text.secondary' }} />
        ) : undefined,
        count,
      };
    })
    .sort(
      (a, b) =>
        Number(a.value === TemplateCategory.UNSPECIFIED) -
          Number(b.value === TemplateCategory.UNSPECIFIED) ||
        a.label.localeCompare(b.label)
    );
};
