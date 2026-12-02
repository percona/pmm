export interface CreateTemplateModalProps {
  open: boolean;
  onClose: () => void;
  initialYaml?: string;
  // Defaults to the add title; the duplicate dialog passes its own.
  title?: string;
}
