import type { FC } from 'react';
import Stack from '@mui/material/Stack';
import type { TemplateCategory } from 'types/alert-templates.types';
import {
  TEMPLATE_CATEGORY_ICON,
  TEMPLATE_CATEGORY_MAP,
} from '../../AlertTemplates.constants';

// A template category with its technology icon.
export const CategoryLabel: FC<{ category: TemplateCategory }> = ({
  category,
}) => {
  const Icon = TEMPLATE_CATEGORY_ICON[category];
  return (
    <Stack
      direction="row"
      alignItems="center"
      gap={1}
      data-testid={`template-category-${category}`}
    >
      {Icon && <Icon fontSize="small" sx={{ color: 'text.secondary' }} />}
      <span>{TEMPLATE_CATEGORY_MAP[category] ?? category}</span>
    </Stack>
  );
};

export default CategoryLabel;
