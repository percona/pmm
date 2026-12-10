import { FC, FormEvent, useState } from 'react';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { Chip } from '@percona/peak-ui';

export const ASK_SUGGESTIONS = [
  'What changed in the last hour?',
  'Which queries take the most time?',
  'How are my databases doing?',
];

interface PromptBoxProps {
  label: string;
  buttonLabel: string;
  placeholder?: string;
  suggestions?: string[];
  disabled?: boolean;
  onSubmit: (prompt: string) => void;
}

export const PromptBox: FC<PromptBoxProps> = ({
  label,
  buttonLabel,
  placeholder,
  suggestions,
  disabled,
  onSubmit,
}) => {
  const [prompt, setPrompt] = useState('');

  const submit = (text: string) => {
    const trimmed = text.trim();
    if (!trimmed || disabled) {
      return;
    }
    onSubmit(trimmed);
    setPrompt('');
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    submit(prompt);
  };

  const showSuggestions =
    !!suggestions?.length && !disabled && prompt.length === 0;

  return (
    <form onSubmit={handleSubmit}>
      <Stack spacing={1}>
        <Stack direction="row" spacing={1} alignItems="flex-start">
          <TextField
            size="small"
            fullWidth
            label={label}
            placeholder={placeholder}
            slotProps={
              placeholder ? { inputLabel: { shrink: true } } : undefined
            }
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
          />
          <Button
            type="submit"
            variant="contained"
            disabled={disabled || !prompt.trim()}
          >
            {buttonLabel}
          </Button>
        </Stack>
        {showSuggestions && (
          <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
            {suggestions.map((suggestion) => (
              <Chip
                key={suggestion}
                size="small"
                variant="outlined"
                label={suggestion}
                onClick={() => submit(suggestion)}
              />
            ))}
          </Stack>
        )}
      </Stack>
    </form>
  );
};
