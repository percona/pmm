import {
  ChangeEvent,
  CSSProperties,
  forwardRef,
  useImperativeHandle,
  useRef,
  type ReactNode,
} from 'react';
import { InputBaseComponentProps } from '@mui/material/InputBase';
import { alpha, useTheme, type Theme } from '@mui/material/styles';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import { Highlight, themes } from 'prism-react-renderer';
import EditorModule from 'react-simple-code-editor';

// The package is CJS (`exports.default`); in a `"type": "module"` app Vite 8
// binds the default import to the whole `module.exports`, so unwrap it once.
const Editor =
  (EditorModule as unknown as { default?: typeof EditorModule }).default ??
  EditorModule;

// Width of the line-number gutter, in px.
const GUTTER = 40;

// How a marked line looks: an error, a change against a baseline, or a line the user can't change.
export type LineMarkTone = 'error' | 'changed' | 'locked';

// Marks by line number, starting at 1.
export type LineMarks = Record<number, LineMarkTone>;

const ICON_STYLE = { fontSize: 13, verticalAlign: 'middle' } as const;

const MARK_ICONS: Record<LineMarkTone, ReactNode> = {
  error: <ErrorOutlineIcon style={ICON_STYLE} />,
  changed: <EditOutlinedIcon style={ICON_STYLE} />,
  locked: <LockOutlinedIcon style={ICON_STYLE} />,
};

const markStyle = (tone: LineMarkTone, theme: Theme): CSSProperties => {
  switch (tone) {
    case 'error':
      return {
        background: alpha(theme.palette.error.main, 0.16),
        boxShadow: `inset 2px 0 0 ${theme.palette.error.main}`,
      };
    case 'changed':
      return {
        background: alpha(theme.palette.success.main, 0.14),
        boxShadow: `inset 2px 0 0 ${theme.palette.success.main}`,
      };
    default:
      return { opacity: 0.55 };
  }
};

const markColor = (tone: LineMarkTone, theme: Theme): string =>
  tone === 'error'
    ? theme.palette.error.main
    : tone === 'changed'
      ? theme.palette.success.main
      : theme.palette.text.secondary;

// ScriptEditorInput adapts react-simple-code-editor (a highlighted <pre> under a
// transparent <textarea>) to MUI's InputBase `inputComponent` contract, so the
// Script field keeps its outlined look, label and react-hook-form wiring. Pass
// `language` (a Prism grammar, python by default for Starlark), `lineNumbers` and
// `lineMarks` (shown only with line numbers) through the field's `inputProps`.
export const ScriptEditorInput = forwardRef<
  HTMLTextAreaElement,
  InputBaseComponentProps
>(function ScriptEditorInput(props, ref) {
  const {
    value,
    onChange,
    onFocus,
    onBlur,
    disabled,
    readOnly,
    placeholder,
    name,
    className,
    language = 'python',
    lineNumbers = false,
    lineMarks: rawLineMarks,
    ...rest
  } = props;
  const lineMarks = rawLineMarks as LineMarks | undefined;
  const theme = useTheme();
  // same scheme the percona-ui CodeBlock resolves per color mode
  const prismTheme =
    theme.palette.mode === 'dark' ? themes.okaidia : themes.nightOwlLight;
  // the editor's own ref only exposes its undo history, so the textarea is
  // reached through a wrapper instead. The wrapper is also the scroll
  // container: scrolling must happen INSIDE the field — scrolling the
  // MuiInputBase root would carry its absolutely-positioned fieldset (the
  // outlined border) away with the content. maxHeight only bites when the
  // field has a bounded height (details pane); in the form it resolves to
  // none and the field grows with the content.
  const wrapperRef = useRef<HTMLDivElement | null>(null);

  // InputBase drives focus through the input ref (e.g. clicking the label)
  useImperativeHandle(
    ref,
    () =>
      ({
        focus: () => wrapperRef.current?.querySelector('textarea')?.focus(),
        get value() {
          return wrapperRef.current?.querySelector('textarea')?.value ?? '';
        },
      }) as unknown as HTMLTextAreaElement,
    []
  );

  return (
    <div
      ref={wrapperRef}
      style={{ width: '100%', maxHeight: '100%', overflow: 'auto' }}
    >
      <Editor
        value={typeof value === 'string' ? value : ''}
        onValueChange={(code) =>
          onChange?.({
            target: { value: code, name },
          } as unknown as ChangeEvent<HTMLTextAreaElement>)
        }
        highlight={(code) => (
          <Highlight code={code} language={language} theme={prismTheme}>
            {({ tokens, getLineProps, getTokenProps }) => (
              <>
                {tokens.map((line, i) => {
                  const mark = lineNumbers ? lineMarks?.[i + 1] : undefined;
                  return (
                    <div
                      key={i}
                      {...getLineProps({ line })}
                      data-line-mark={mark}
                      style={{
                        position: 'relative',
                        ...(mark && markStyle(mark, theme)),
                      }}
                    >
                      {lineNumbers && (
                        // Sits in the editor's left padding, so the text stays aligned with the textarea.
                        <span
                          aria-hidden
                          style={{
                            position: 'absolute',
                            left: -GUTTER,
                            width: GUTTER - 6,
                            display: 'flex',
                            justifyContent: 'space-between',
                            alignItems: 'center',
                            color: theme.palette.text.disabled,
                            userSelect: 'none',
                          }}
                        >
                          <span
                            style={{ color: mark && markColor(mark, theme) }}
                          >
                            {mark && MARK_ICONS[mark]}
                          </span>
                          <span style={{ paddingRight: 6 }}>{i + 1}</span>
                        </span>
                      )}
                      {line.map((token, key) => (
                        <span key={key} {...getTokenProps({ token })} />
                      ))}
                    </div>
                  );
                })}
              </>
            )}
          </Highlight>
        )}
        onFocus={onFocus}
        onBlur={onBlur}
        disabled={disabled}
        readOnly={readOnly}
        placeholder={placeholder}
        name={name}
        className={className}
        padding={
          lineNumbers ? { top: 0, right: 0, bottom: 0, left: GUTTER } : 0
        }
        style={{
          ...(theme.typography.code as CSSProperties),
          width: '100%',
          fontSize: 13,
          lineHeight: 1.5,
          // roughly the 8 rows the plain textarea showed before
          minHeight: 160,
          // the transparent textarea's caret inherits this color
          color: theme.palette.text.primary,
        }}
        {...rest}
      />
    </div>
  );
});
