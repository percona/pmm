import { useAssistantSettings } from 'hooks/api/useAssistant';
import { useWebMcpEnabled } from '../WebMcpTools';

// Whether this user can use the assistant in this tab; undefined until PMM Server answers.
export const useAssistantAvailable = (): boolean | undefined => {
  const webMcpEnabled = useWebMcpEnabled();
  const { data: settings, isPending } = useAssistantSettings({
    enabled: !!webMcpEnabled,
  });
  if (!webMcpEnabled) {
    return webMcpEnabled;
  }
  // PMM Server turns the assistant on only with a base URL and a model.
  return isPending ? undefined : !!settings?.enabled;
};
