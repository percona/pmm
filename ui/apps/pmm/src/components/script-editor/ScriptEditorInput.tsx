import {
  ChangeEvent,
  CSSProperties,
  forwardRef,
  useImperativeHandle,
  useRef,
} from 'react';
import { InputBaseComponentProps } from '@mui/material/InputBase';
import { useTheme } from '@mui/material/styles';
import { Highlight, themes } from 'prism-react-renderer';
import EditorModule from 'react-simple-code-editor';

// The package is CJS (`exports.default`); in a `"type": "module"` app Vite 8
// binds the default import to the whole `module.exports`, so unwrap it once.
const Editor =
  (EditorModule as unknown as { default?: typeof EditorModule }).default ??
  EditorModule;

// Width of the line-number gutter, in px.
const GUTTER = 40;

// ScriptEditorInput adapts react-simple-code-editor (a highlighted <pre> under a
// transparent <textarea>) to MUI's InputBase `inputComponent` contract, so the
// Script field keeps its outlined look, label and react-hook-form wiring. Pass
// `language` (a Prism grammar, python by default for Starlark) and `lineNumbers`
// through the field's `inputProps`.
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
    ...rest
  } = props;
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
                {tokens.map((line, i) => (
                  <div
                    key={i}
                    {...getLineProps({ line })}
                    style={{ position: 'relative' }}
                  >
                    {lineNumbers && (
                      // Sits in the editor's left padding, so the text stays aligned with the textarea.
                      <span
                        aria-hidden
                        style={{
                          position: 'absolute',
                          left: -GUTTER,
                          width: GUTTER - 12,
                          textAlign: 'right',
                          color: theme.palette.text.disabled,
                          userSelect: 'none',
                        }}
                      >
                        {i + 1}
                      </span>
                    )}
                    {line.map((token, key) => (
                      <span key={key} {...getTokenProps({ token })} />
                    ))}
                  </div>
                ))}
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
