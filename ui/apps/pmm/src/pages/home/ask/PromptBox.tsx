import { FC, FormEvent, useState } from 'react';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';

interface PromptBoxProps {
  label: string;
  buttonLabel: string;
  disabled?: boolean;
  onSubmit: (prompt: string) => void;
}

export const PromptBox: FC<PromptBoxProps> = ({
  label,
  buttonLabel,
  disabled,
  onSubmit,
}) => {
  const [prompt, setPrompt] = useState('');

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = prompt.trim();
    if (!trimmed || disabled) {
      return;
    }
    onSubmit(trimmed);
    setPrompt('');
  };

  return (
    <form onSubmit={handleSubmit}>
      <Stack direction="row" spacing={1} alignItems="flex-start">
        <TextField
          size="small"
          fullWidth
          label={label}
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
    </form>
  );
};
