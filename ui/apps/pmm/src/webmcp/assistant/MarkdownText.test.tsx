import { fireEvent, render, screen } from '@testing-library/react';
import { LocationProbe } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { describe, expect, it } from 'vitest';
import { MarkdownText } from './MarkdownText';

const renderText = (text: string) =>
  render(
    <TestWrapper>
      <div data-testid="text">
        <MarkdownText>{text}</MarkdownText>
      </div>
      <LocationProbe />
    </TestWrapper>
  );
const shown = () => screen.getByTestId('text');

describe('MarkdownText', () => {
  it('renders headings, lists, tables and code', () => {
    renderText(
      '### Findings\n\n- one\n- **two**\n\n| a | b |\n| - | - |\n| 1 | `x` |\n\n```sql\nSELECT 1;\n```'
    );

    expect(
      screen.getByRole('heading', { name: 'Findings' })
    ).toBeInTheDocument();
    expect(screen.getAllByRole('listitem')).toHaveLength(2);
    expect(screen.getByRole('cell', { name: 'x' })).toBeInTheDocument();
    expect(screen.getByText('SELECT 1;')).toBeInTheDocument();
    expect(screen.getByText('sql')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /copy/i })).toBeInTheDocument();
  });

  it.each([
    '![Load](https://evil.example/p.png?d=secret)',
    '![Load](/graph/render/d/x)',
    '![Load][1]\n\n[1]: https://evil.example/p.png',
  ])('loads no image from %s', (text) => {
    renderText(text);

    expect(shown().querySelector('img')).toBeNull();
    expect(shown()).toHaveTextContent(/^Load$/);
  });

  it('shows raw HTML as text', () => {
    renderText(
      '<img src="https://evil.example/p.png" onerror="alert(1)">\n\nHi <b>you</b><script>alert(1)</script>'
    );

    expect(shown().querySelector('img, b, script')).toBeNull();
    expect(shown()).toHaveTextContent('<img src="https://evil.example/p.png"');
    expect(shown()).toHaveTextContent('Hi <b>you</b>');
  });

  it.each([
    ['/graph/d/pmm-qan/x?from=now-1h', '/graph/d/pmm-qan/x?from=now-1h'],
    ['/pmm-ui/assistant/investigations/1', '/assistant/investigations/1'],
    [`${location.origin}/inventory/services`, '/inventory/services'],
    // PMM's public address, which is not the one of this tab.
    ['https://pmm.example.com/graph/d/pmm-home', '/graph/d/pmm-home'],
  ])('opens %s in this PMM', (href, path) => {
    renderText(`See [the page](${href})`);

    const link = screen.getByRole('link', { name: 'the page' });
    expect(link).toHaveAttribute('href', path);
    expect(link).not.toHaveAttribute('target');
    fireEvent.click(link);
    expect(screen.getByTestId('location-probe')).toHaveTextContent(path);
  });

  it.each([
    ['https://evil.example/x', 'Docs (https://evil.example/x)'],
    ['//evil.example/x', 'Docs'],
    ['/.//evil.example/x', 'Docs'],
    [
      'https://evil.example//graph/d/x',
      'Docs (https://evil.example//graph/d/x)',
    ],
    ['javascript:alert(1)', 'Docs'],
    ['/graph/logout', 'Docs'],
    ['#top', 'Docs'],
  ])('makes no link of %s', (href, text) => {
    renderText(`[Docs](${href})`);

    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    expect(shown()).toHaveTextContent(text);
  });

  it('shows a bare address once, without a link', () => {
    renderText('Read https://docs.example.com/a and www.example.com');

    expect(screen.queryByRole('link')).not.toBeInTheDocument();
    expect(shown()).toHaveTextContent(
      'Read https://docs.example.com/a and www.example.com'
    );
  });

  it('shows the label of a link that is still being written', () => {
    renderText('Open [the query](/graph/d/pmm-qan/x?from=17000');

    expect(shown()).toHaveTextContent(/^Open the query$/);
  });

  it('closes a code block that is still being written', () => {
    renderText('```sql\nSELECT *');

    expect(screen.getByText('SELECT *')).toBeInTheDocument();
  });
});
