import { LandingRedirect } from 'components/redirect';
import { AssistantPage } from 'pages/assistant';
import { AssistantPagePage } from 'pages/assistant-page';
import { HomePage } from 'pages/home';
import { SharedPagePage } from 'pages/shared-page';
import { Fragment, isValidElement } from 'react';
import { matchRoutes } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import router from './router';

// Node can't load the @percona/percona-ui build that it imports.
vi.mock('@pmm/plugins-om', () => ({ OmApp: () => null }));

const pageAt = (path: string) => {
  const element = matchRoutes(router.routes, `/pmm-ui${path}`, '/pmm-ui')?.at(
    -1
  )?.route.element;
  return isValidElement(element) ? element.type : undefined;
};

describe('router', () => {
  it.each([
    ['/', LandingRedirect],
    ['/graph', LandingRedirect],
    ['/graph/', LandingRedirect],
    ['/graph/d/pmm-home', Fragment],
    ['/home', HomePage],
    ['/assistant', AssistantPage],
    ['/assistant/pages/p1', AssistantPagePage],
    ['/assistant/shared/s1', SharedPagePage],
  ])('opens %s', (path, page) => {
    expect(pageAt(path)).toBe(page);
  });
});
