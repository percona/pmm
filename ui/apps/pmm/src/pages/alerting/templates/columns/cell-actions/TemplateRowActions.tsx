import type { ReactNode } from 'react';
import Divider from '@mui/material/Divider';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import AddAlertOutlinedIcon from '@mui/icons-material/AddAlertOutlined';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import FileDownloadOutlinedIcon from '@mui/icons-material/FileDownloadOutlined';
import LibraryAddOutlinedIcon from '@mui/icons-material/LibraryAddOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import type { Template } from 'types/alert-templates.types';
import { isTemplateEditable } from 'utils/alert-templates.utils';
import { Messages } from '../../AlertTemplates.messages';

export interface TemplateActionHandlers {
  onCreateRule: (template: Template) => void;
  onView: (template: Template) => void;
  onDuplicate: (template: Template) => void;
  onCopy: (template: Template) => void;
  onDownload: (template: Template) => void;
  onEdit: (template: Template) => void;
  onDelete: (template: Template) => void;
}

interface Options extends TemplateActionHandlers {
  template: Template;
  canManage: boolean;
  closeMenu: () => void;
}

export const getTemplateRowActions = ({
  template,
  canManage,
  closeMenu,
  onCreateRule,
  onView,
  onDuplicate,
  onCopy,
  onDownload,
  onEdit,
  onDelete,
}: Options): ReactNode[] => {
  const editable = isTemplateEditable(template);
  const run = (action: (template: Template) => void) => () => {
    closeMenu();
    action(template);
  };

  const items: ReactNode[] = [];
  if (canManage) {
    items.push(
      <MenuItem
        key="create-rule"
        data-testid="create-alert-rule"
        onClick={run(onCreateRule)}
      >
        <ListItemIcon>
          <AddAlertOutlinedIcon fontSize="small" />
        </ListItemIcon>
        <ListItemText>{Messages.actions.createRule}</ListItemText>
      </MenuItem>
    );
  }
  items.push(
    <MenuItem
      key="view"
      data-testid="view-alert-template"
      onClick={run(onView)}
    >
      <ListItemIcon>
        <VisibilityOutlinedIcon fontSize="small" />
      </ListItemIcon>
      <ListItemText>{Messages.actions.view}</ListItemText>
    </MenuItem>
  );
  if (canManage) {
    items.push(
      <MenuItem
        key="duplicate"
        data-testid="duplicate-alert-template"
        onClick={run(onDuplicate)}
      >
        <ListItemIcon>
          <LibraryAddOutlinedIcon fontSize="small" />
        </ListItemIcon>
        <ListItemText>{Messages.actions.duplicate}</ListItemText>
      </MenuItem>
    );
  }
  items.push(
    <Divider key="divider-export" />,
    <MenuItem
      key="copy"
      data-testid="copy-alert-template"
      onClick={run(onCopy)}
    >
      <ListItemIcon>
        <ContentCopyIcon fontSize="small" />
      </ListItemIcon>
      <ListItemText>{Messages.actions.copy}</ListItemText>
    </MenuItem>,
    <MenuItem
      key="download"
      data-testid="export-alert-template"
      onClick={run(onDownload)}
    >
      <ListItemIcon>
        <FileDownloadOutlinedIcon fontSize="small" />
      </ListItemIcon>
      <ListItemText>{Messages.actions.download}</ListItemText>
    </MenuItem>
  );
  if (!canManage) {
    return items;
  }

  items.push(
    <Divider key="divider-manage" />,
    editable ? (
      <MenuItem
        key="edit"
        data-testid="edit-alert-template"
        onClick={run(onEdit)}
      >
        <ListItemIcon>
          <EditOutlinedIcon fontSize="small" />
        </ListItemIcon>
        <ListItemText>{Messages.actions.edit}</ListItemText>
      </MenuItem>
    ) : (
      <MenuItem key="edit" disabled data-testid="edit-alert-template">
        <ListItemIcon>
          <EditOutlinedIcon fontSize="small" />
        </ListItemIcon>
        <ListItemText secondary={Messages.actions.builtInReadOnly}>
          {Messages.actions.edit}
        </ListItemText>
      </MenuItem>
    )
  );
  if (editable) {
    items.push(
      <MenuItem
        key="delete"
        data-testid="delete-alert-template"
        onClick={run(onDelete)}
        sx={{ color: 'error.main' }}
      >
        <ListItemIcon sx={{ color: 'inherit' }}>
          <DeleteOutlineIcon fontSize="small" />
        </ListItemIcon>
        <ListItemText>{Messages.actions.delete}</ListItemText>
      </MenuItem>
    );
  }
  return items;
};
