import { act, fireEvent, render, screen } from '@testing-library/react';
import { describe, it, expect, vi } from 'vitest';
import { ServiceType } from 'types/services.types';
import { ServicesAutocompleteInput } from './index';

const services = [
  {
    serviceId: 'a',
    serviceName: 'alpha',
    serviceType: ServiceType.mysql,
    clusterName: '',
  },
  {
    serviceId: 'b',
    serviceName: 'beta',
    serviceType: ServiceType.mysql,
    clusterName: '',
  },
] as never;

const wrapOf = (tagPresentation: 'label' | 'tags') => {
  const { container } = render(
    <ServicesAutocompleteInput
      tagPresentation={tagPresentation}
      services={services}
      serviceIds={['a', 'b']}
      onServiceIdsChange={() => {}}
    />
  );
  const root = container.querySelector('.MuiAutocomplete-inputRoot')!;

  return getComputedStyle(root).flexWrap;
};

// Two services in one cluster, so the cluster row toggles both at once.
const clusteredServices = [
  {
    serviceId: 'a',
    serviceName: 'alpha',
    serviceType: ServiceType.mysql,
    clusterName: 'cluster-1',
  },
  {
    serviceId: 'b',
    serviceName: 'beta',
    serviceType: ServiceType.mysql,
    clusterName: 'cluster-1',
  },
] as never;

// A cluster whose services disagree on technology, disabled in a single-technology view.
const mixedClusterServices = [
  {
    serviceId: 'm1',
    serviceName: 'mysql-node',
    serviceType: ServiceType.mysql,
    clusterName: 'mixed-cluster',
  },
  {
    serviceId: 'm2',
    serviceName: 'mongo-node',
    serviceType: ServiceType.mongodb,
    clusterName: 'mixed-cluster',
  },
] as never;

const renderPicker = (serviceIds: string[] = []) => {
  const onServiceIdsChange = vi.fn();
  render(
    <ServicesAutocompleteInput
      services={clusteredServices}
      serviceIds={serviceIds}
      onServiceIdsChange={onServiceIdsChange}
    />
  );
  const input = screen.getByRole('combobox');
  fireEvent.mouseDown(input);

  return { input, onServiceIdsChange };
};

// Hovers rather than counting ArrowDown presses, whose start index depends on the selection.
const highlight = (label: string) => {
  const option = screen
    .getAllByRole('option')
    .find((element) => element.textContent === label);
  if (!option) {
    throw new Error(`no option labelled ${label}`);
  }
  fireEvent.mouseMove(option);
};

// MUI resets the search of an unfocused input.
const typeSearch = (input: HTMLElement, text: string) => {
  act(() => input.focus());
  fireEvent.change(input, { target: { value: text } });
  expect(input).toHaveValue(text);
};

const highlightByKeyboard = (input: HTMLElement, label: string) => {
  for (let i = 0; i < 10; i++) {
    fireEvent.keyDown(input, { key: 'ArrowDown' });
    const focused = document.querySelector(
      '.MuiAutocomplete-option.Mui-focused'
    );
    if (focused?.textContent === label) {
      return;
    }
  }
  throw new Error(`the arrow keys never reached ${label}`);
};

describe('ServicesAutocompleteInput', () => {
  it('keeps the one-line summary on one line', () => {
    expect(wrapOf('label')).toBe('nowrap');
  });

  it('leaves the chip presentation free to wrap', () => {
    // Forcing nowrap on the chip row would squeeze the text input.
    expect(wrapOf('tags')).not.toBe('nowrap');
  });

  // The keyboard never reaches the row's onClick, and MUI's own Enter drops cluster options.
  it('toggles a cluster with Enter', () => {
    const { input, onServiceIdsChange } = renderPicker();

    highlight('cluster-1');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).toHaveBeenCalledWith(['a', 'b']);
  });

  it('toggles a cluster with Space', () => {
    const { input, onServiceIdsChange } = renderPicker();

    highlightByKeyboard(input, 'cluster-1');
    fireEvent.keyDown(input, { key: ' ' });

    expect(onServiceIdsChange).toHaveBeenCalledWith(['a', 'b']);
  });

  it('leaves Space to the input over a hovered cluster', () => {
    const { input, onServiceIdsChange } = renderPicker();

    highlight('cluster-1');
    const event = new KeyboardEvent('keydown', {
      key: ' ',
      bubbles: true,
      cancelable: true,
    });
    input.dispatchEvent(event);

    expect(onServiceIdsChange).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it('leaves Space to a search in progress', () => {
    const { input, onServiceIdsChange } = renderPicker();

    typeSearch(input, 'clu');
    highlightByKeyboard(input, 'cluster-1');
    fireEvent.keyDown(input, { key: ' ' });

    expect(onServiceIdsChange).not.toHaveBeenCalled();
  });

  it('still toggles a cluster found by a search with Enter', () => {
    const { input, onServiceIdsChange } = renderPicker();

    typeSearch(input, 'clu');
    highlightByKeyboard(input, 'cluster-1');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).toHaveBeenCalledWith(['a', 'b']);
  });

  it('forgets the highlight when the list closes', () => {
    const { input, onServiceIdsChange } = renderPicker();

    highlightByKeyboard(input, 'cluster-1');
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
    fireEvent.keyDown(input, { key: 'Enter' });
    // Reopened, the list highlights nothing until the user moves to a row.
    fireEvent.mouseDown(input);
    expect(screen.getByRole('listbox')).toBeInTheDocument();
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).not.toHaveBeenCalled();
  });

  it('forgets the highlight when the search changes', () => {
    const { input, onServiceIdsChange } = renderPicker();

    highlightByKeyboard(input, 'cluster-1');
    typeSearch(input, 'b');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).not.toHaveBeenCalledWith(['a', 'b']);
  });

  it('keeps a cluster highlighted through a search that leaves it listed', () => {
    const { input, onServiceIdsChange } = renderPicker();

    typeSearch(input, 'cl');
    highlightByKeyboard(input, 'cluster-1');
    typeSearch(input, 'clu');
    expect(
      document.querySelector('.MuiAutocomplete-option.Mui-focused')
    ).toHaveTextContent('cluster-1');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).toHaveBeenCalledWith(['a', 'b']);
  });

  it('clears a fully selected cluster with Enter', () => {
    const { input, onServiceIdsChange } = renderPicker(['a', 'b']);

    highlight('cluster-1');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).toHaveBeenCalledWith([]);
  });

  it('does not hijack Enter on a plain service row', () => {
    // MUI's own Enter may select the hovered row; only the cluster toggle would add its sibling.
    const { input, onServiceIdsChange } = renderPicker();

    highlight('alpha');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).not.toHaveBeenCalledWith(['a', 'b']);
  });

  it('does not toggle a disabled cluster', () => {
    const onServiceIdsChange = vi.fn();
    render(
      <ServicesAutocompleteInput
        singleTechnology
        services={mixedClusterServices}
        serviceIds={[]}
        onServiceIdsChange={onServiceIdsChange}
      />
    );
    const input = screen.getByRole('combobox');
    fireEvent.mouseDown(input);

    highlight('mixed-cluster');
    fireEvent.keyDown(input, { key: 'Enter' });

    expect(onServiceIdsChange).not.toHaveBeenCalled();
  });

  it('heads each group with its technology', () => {
    renderPicker();

    expect(screen.getByText('MySQL')).toBeInTheDocument();
  });

  it('leaves out the group header for a technology without a label', () => {
    render(
      <ServicesAutocompleteInput
        services={
          [
            {
              serviceId: 'p',
              serviceName: 'pg',
              serviceType: ServiceType.posgresql,
              clusterName: '',
            },
          ] as never
        }
        serviceIds={[]}
        onServiceIdsChange={() => {}}
      />
    );
    fireEvent.mouseDown(screen.getByRole('combobox'));

    expect(screen.getAllByRole('option')).toHaveLength(1);
    expect(
      document.querySelector('.MuiAutocomplete-groupLabel')
    ).not.toBeInTheDocument();
  });
});
