import { isValidElement } from 'react';
import { Navigate, RouteObject } from 'react-router-dom';
import router from './router';

vi.mock('@pmm-extensions/plugins-atw', () => ({ AtwApp: () => null }));
vi.mock('@pmm/plugins-om', () => ({ OmApp: () => null }));
vi.mock('@pmm-extensions/framework', () => ({
  SchemaDrivenPlugin: () => null,
}));

const findNavChildren = (): RouteObject[] => {
  const providers = router.routes[0];
  const nav = providers.children?.find((route) => route.children);
  return nav?.children ?? [];
};

describe('router', () => {
  it('redirects the empty route to the native Home', () => {
    const index = findNavChildren().find((route) => route.path === '');

    expect(isValidElement(index?.element)).toBe(true);
    const element = index?.element as React.ReactElement<{ to: string }>;
    expect(element.type).toBe(Navigate);
    expect(element.props.to).toBe('home');
  });

  it('serves the Home at /home', () => {
    expect(findNavChildren().some((route) => route.path === 'home')).toBe(true);
  });
});
