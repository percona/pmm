import { PanelPlugin } from '@grafana/data';
import { AssistantPanel } from './AssistantPanel';

export const plugin = new PanelPlugin(AssistantPanel);
