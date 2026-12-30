import { type PageContent, parsePageContent } from './pageContent';

// The content of a page, or undefined when this version of PMM doesn't know it.
export const readPageContent = (json: string): PageContent | undefined => {
  try {
    return parsePageContent(json);
  } catch {
    return undefined;
  }
};
