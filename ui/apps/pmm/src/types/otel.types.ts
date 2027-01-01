import { StringArray } from './settings.types';

/** Rules for secrets in logs. A list that is left out stays as it is stored. */
export interface MaskingRules {
  maskNames?: StringArray;
  maskPatterns?: StringArray;
}

export interface TestMaskingRequest extends MaskingRules {
  text: string;
}

export interface TestMaskingResponse {
  text: string;
}
