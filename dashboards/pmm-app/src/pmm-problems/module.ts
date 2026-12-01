import { PanelPlugin } from '@grafana/data';
import { ProblemsPanel } from './ProblemsPanel';

export const plugin = new PanelPlugin(ProblemsPanel);
