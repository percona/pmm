import { StepType } from '@reactour/tour';

export type TourName = 'product' | 'alerting';

export type TourStepType = StepType & {
  // Highlighted as separate areas, instead of one around all of them.
  highlightedGroups?: string[][];
};

export type StepsMap = Record<TourName, TourStepType[]>;

export interface TourContextProps {
  startTour: (tourName: TourName) => void;
  endTour: () => void;
}
