import { render, screen } from '@testing-library/react';
import {
  createMemoryRouter,
  RouterProvider,
  useLocation,
} from 'react-router-dom';
import { alertingTemplatesRedirects } from './alertingTemplatesRedirects';

const Page = ({ name }: { name: string }) => {
  const { search } = useLocation();
  return <div>{`${name}${search}`}</div>;
};

const renderAt = (path: string) =>
  render(
    <RouterProvider
      router={createMemoryRouter(
        [
          ...alertingTemplatesRedirects,
          {
            path: 'alerting/alert-rule-templates',
            element: <Page name="Templates" />,
          },
          {
            path: 'alerting/new-from-template',
            element: <Page name="Create rule" />,
          },
        ],
        { initialEntries: [path] }
      )}
    />
  );

describe('alertingTemplatesRedirects', () => {
  it.each([
    ['/graph/alerting/alert-rule-templates', 'Templates'],
    [
      '/graph/alerting/new-from-template?template=pmm_mysql_down',
      'Create rule?template=pmm_mysql_down',
    ],
  ])('redirects %s to %s', async (path, page) => {
    renderAt(path);

    expect(await screen.findByText(page)).toBeInTheDocument();
  });
});
