import ArrowDownward from '@mui/icons-material/ArrowDownward';
import ArrowUpward from '@mui/icons-material/ArrowUpward';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import EditOutlined from '@mui/icons-material/EditOutlined';
import MoreVert from '@mui/icons-material/MoreVert';
import WidthFull from '@mui/icons-material/WidthFull';
import WidthNormal from '@mui/icons-material/WidthNormal';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import { EmptyState } from '@percona/peak-ui';
import { type FC, type ReactNode, useEffect, useRef, useState } from 'react';
import {
  isPageText,
  type PageContent,
  type PageText,
} from 'webmcp/assistant/pages/pageContent';
import {
  changeText,
  itemName,
  moveItem,
  type PageItem,
  removeItem,
  toggleWidth,
} from 'webmcp/assistant/pages/pageEdits';
import { PageGrid } from 'webmcp/assistant/pages/PageGrid';
import { Messages } from './AssistantPagePage.messages';
import { TextDialog } from './TextDialog';

interface PageBlocksProps {
  content: PageContent;
  isSaving: boolean;
  onChange: (content: PageContent, onSaved?: () => void) => void;
}

// The blocks of a page, with a menu for each to change it.
export const PageBlocks: FC<PageBlocksProps> = ({
  content,
  isSaving,
  onChange,
}) => {
  const { blocks } = content;
  const gridRef = useRef<HTMLUListElement>(null);
  const buttonsRef = useRef(new Map<string, HTMLButtonElement>());
  // The block that gets the focus once the page has changed; the list gets it when there is none.
  const focusRef = useRef<{ id?: string }>(undefined);
  // It keeps its block while it closes.
  const [menu, setMenu] = useState<{ anchor: HTMLElement; id: string }>();
  const [isMenuOpen, setIsMenuOpen] = useState(false);
  // The text as it was when its dialog opened.
  const [editing, setEditing] = useState<PageText>();
  const [textError, setTextError] = useState<string>();
  const position = blocks.findIndex(({ id }) => id === menu?.id);
  const item = position < 0 ? undefined : blocks[position];

  // A browser takes the focus away from an element that moves or goes.
  useEffect(() => {
    if (focusRef.current) {
      const { id } = focusRef.current;
      focusRef.current = undefined;
      ((id && buttonsRef.current.get(id)) || gridRef.current)?.focus();
    }
  }, [content]);

  const change = (content: PageContent, focusId?: string) => {
    focusRef.current = { id: focusId };
    onChange(content);
  };

  const openText = (text: PageText) => {
    setTextError(undefined);
    setEditing(text);
  };

  const saveText = ({ id, text: before }: PageText, text: string) => {
    const current = blocks.find((item) => item.id === id);
    // The assistant or another tab can have changed the page behind the dialog.
    if (!current || !isPageText(current) || current.text !== before) {
      setTextError(Messages.textChanged);
      return;
    }
    onChange(changeText(content, id, text), () => setEditing(undefined));
  };

  const option = (
    icon: ReactNode,
    label: string,
    action: (item: PageItem) => void,
    disabled = false
  ) => (
    <MenuItem
      disabled={disabled || isSaving}
      onClick={() => {
        setIsMenuOpen(false);
        if (item) {
          action(item);
        }
      }}
    >
      <ListItemIcon>{icon}</ListItemIcon>
      <ListItemText>{label}</ListItemText>
    </MenuItem>
  );

  return (
    <>
      <PageGrid
        ref={gridRef}
        content={content}
        renderActions={(item) => (
          <IconButton
            ref={(button) => {
              if (button) {
                buttonsRef.current.set(item.id, button);
              } else {
                buttonsRef.current.delete(item.id);
              }
            }}
            size="small"
            aria-label={Messages.actions(itemName(item))}
            aria-haspopup="menu"
            onClick={({ currentTarget }) => {
              setMenu({ anchor: currentTarget, id: item.id });
              setIsMenuOpen(true);
            }}
          >
            <MoreVert fontSize="inherit" />
          </IconButton>
        )}
      />
      {blocks.length === 0 && (
        <EmptyState title={Messages.empty} description={Messages.emptyReason} />
      )}
      <Menu
        open={isMenuOpen && !!item}
        anchorEl={menu?.anchor}
        onClose={() => setIsMenuOpen(false)}
      >
        {item &&
          isPageText(item) &&
          option(<EditOutlined fontSize="small" />, Messages.editText, () =>
            openText(item)
          )}
        {option(
          <ArrowUpward fontSize="small" />,
          Messages.moveUp,
          ({ id }) => change(moveItem(content, id, -1), id),
          position < 1
        )}
        {option(
          <ArrowDownward fontSize="small" />,
          Messages.moveDown,
          ({ id }) => change(moveItem(content, id, 1), id),
          position === blocks.length - 1
        )}
        {option(
          item?.width ? (
            <WidthFull fontSize="small" />
          ) : (
            <WidthNormal fontSize="small" />
          ),
          item?.width ? Messages.fullWidth : Messages.halfWidth,
          ({ id }) => change(toggleWidth(content, id), id)
        )}
        {option(
          <DeleteOutline fontSize="small" color="error" />,
          Messages.remove,
          ({ id }) =>
            change(
              removeItem(content, id),
              (blocks[position + 1] ?? blocks[position - 1])?.id
            )
        )}
      </Menu>
      {editing && (
        <TextDialog
          text={editing.text}
          isPending={isSaving}
          error={textError}
          onSave={(text) => saveText(editing, text)}
          onClose={() => setEditing(undefined)}
        />
      )}
    </>
  );
};
