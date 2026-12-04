import type { FC } from 'react';
import Divider from '@mui/material/Divider';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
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
import { RowOverflowMenu } from './RowOverflowMenu';

export interface TemplateActionHandlers {
  onCreateRule: (template: Template) => void;
  onView: (template: Template) => void;
  onDuplicate: (template: Template) => void;
  onCopy: (template: Template) => void;
  onDownload: (template: Template) => void;
  onEdit: (template: Template) => void;
  onDelete: (template: Template) => void;
}

interface Props extends TemplateActionHandlers {
  template: Template;
  canManage: boolean;
}

export const TemplateRowActions: FC<Props> = ({
  template,
  canManage,
  onCreateRule,
  onView,
  onDuplicate,
  onCopy,
  onDownload,
  onEdit,
  onDelete,
}) => {
  const editable = isTemplateEditable(template);

  return (
    <Stack
      direction="row"
      alignItems="center"
      justifyContent="center"
      gap={0.5}
    >
      {canManage && (
        <Tooltip title={Messages.actions.createRule} arrow>
          <IconButton
            size="small"
            aria-label={Messages.actions.createRule}
            data-testid="create-alert-rule"
            onClick={() => onCreateRule(template)}
          >
            <AddAlertOutlinedIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      )}
      <RowOverflowMenu
        label={Messages.actions.more}
        data-testid="template-actions-menu"
      >
        {(close) => {
          const run = (action: (template: Template) => void) => () => {
            close();
            action(template);
          };

          return [
            <MenuItem
              key="view"
              data-testid="view-alert-template"
              onClick={run(onView)}
            >
              <ListItemIcon>
                <VisibilityOutlinedIcon fontSize="small" />
              </ListItemIcon>
              <ListItemText>{Messages.actions.view}</ListItemText>
            </MenuItem>,
            canManage && (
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
            ),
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
            </MenuItem>,
            canManage && <Divider key="divider-manage" />,
            canManage &&
              (editable ? (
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
              )),
            canManage && editable && (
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
            ),
          ];
        }}
      </RowOverflowMenu>
    </Stack>
  );
};

export default TemplateRowActions;
