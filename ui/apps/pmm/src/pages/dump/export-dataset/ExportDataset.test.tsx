import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { listDumps, startDump } from 'api/dump';
import { listServices } from 'api/services';
import { DumpStatus } from 'types/dump.types';
import {
  TEST_DUMP,
  TEST_SERVICES_WITH_ONE_MYSQL,
  TEST_USER_ADMIN,
  TEST_USER_VIEWER,
} from 'utils/testStubs';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { ExportDataset } from './ExportDataset';

vi.mock('api/dump');
vi.mock('api/services');

const renderForm = () =>
  render(
    <TestWrapper>
      {wrapWithQueryProvider(wrapWithSnackbarProvider(<ExportDataset />))}
    </TestWrapper>
  );

const createButton = () => screen.getByTestId('create-dataset-submit-button');

describe('ExportDataset', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listServices).mockResolvedValue(TEST_SERVICES_WITH_ONE_MYSQL);
    vi.mocked(listDumps).mockResolvedValue({ dumps: [TEST_DUMP] });
    vi.mocked(startDump).mockResolvedValue({ dumpId: 'new' });
  });

  it('defaults to all services and to exporting even when busy', async () => {
    renderForm();

    expect(
      await screen.findByRole('radio', { name: 'All services (1)' })
    ).toBeChecked();
    expect(
      screen.getByLabelText(/^Export even when PMM Server is busy/)
    ).toBeChecked();
  });

  it('shows the service picker only for selected services', async () => {
    renderForm();
    expect(
      screen.queryByTestId('service-select-input')
    ).not.toBeInTheDocument();

    fireEvent.click(
      await screen.findByRole('radio', { name: 'Only selected services' })
    );

    expect(screen.getByTestId('service-select-input')).toBeVisible();
  });

  it('says a service is needed as soon as only selected services are chosen', async () => {
    renderForm();

    fireEvent.click(
      await screen.findByRole('radio', { name: 'Only selected services' })
    );

    expect(
      await screen.findByText('Select at least one service.')
    ).toBeVisible();
    expect(createButton()).toBeDisabled();

    fireEvent.click(screen.getByRole('radio', { name: 'All services (1)' }));

    await waitFor(() =>
      expect(
        screen.queryByText('Select at least one service.')
      ).not.toBeInTheDocument()
    );
    await waitFor(() => expect(createButton()).toBeEnabled());
  });

  it('sends an empty service list for all services', async () => {
    renderForm();
    await screen.findByRole('radio', { name: 'All services (1)' });
    await waitFor(() => expect(createButton()).toBeEnabled());

    fireEvent.click(createButton());

    await waitFor(() => expect(startDump).toHaveBeenCalled());
    const payload = vi.mocked(startDump).mock.calls[0][0];
    expect(payload).toEqual(
      expect.objectContaining({ serviceNames: [], ignoreLoad: true })
    );
    expect(payload).not.toHaveProperty('serviceScope');
  });

  it('still offers all services when services fail to load', async () => {
    vi.mocked(listServices).mockRejectedValue(new Error('down'));
    renderForm();

    expect(await screen.findByRole('button', { name: 'Retry' })).toBeVisible();
    expect(screen.getByRole('radio', { name: 'All services' })).toBeChecked();
    await waitFor(() => expect(createButton()).toBeEnabled());
  });

  it('warns that only one export runs at a time but still allows creating', async () => {
    vi.mocked(listDumps).mockResolvedValue({
      dumps: [{ ...TEST_DUMP, status: DumpStatus.InProgress }],
    });
    renderForm();

    expect(
      await screen.findByText(
        'Another dataset is being created. PMM Server runs one export at a time, so wait until it finishes.'
      )
    ).toBeVisible();
    await waitFor(() => expect(createButton()).toBeEnabled());
  });

  it.each([
    ['start', 'dump-start-time-input'],
    ['end', 'dump-end-time-input'],
  ])('blocks creating after the %s time is cleared', async (_, testId) => {
    renderForm();
    await waitFor(() => expect(createButton()).toBeEnabled());

    fireEvent.change(screen.getByTestId(testId), { target: { value: '' } });

    expect(await screen.findByText('Enter a date and time.')).toBeVisible();
    expect(createButton()).toBeDisabled();
  });

  it('says when a typed time is in the future', async () => {
    renderForm();
    await waitFor(() => expect(createButton()).toBeEnabled());

    fireEvent.change(screen.getByTestId('dump-end-time-input'), {
      target: { value: '12/31/2099 11:59 PM' },
    });

    expect(
      await screen.findByText("Choose a time that isn't in the future.")
    ).toBeVisible();
    expect(createButton()).toBeDisabled();
  });

  it('says when the end is before the start', async () => {
    renderForm();
    await waitFor(() => expect(createButton()).toBeEnabled());

    fireEvent.change(screen.getByTestId('dump-end-time-input'), {
      target: { value: '01/01/2020 12:00 AM' },
    });

    expect(
      await screen.findByText('Choose a start time before the end time.')
    ).toBeVisible();
    expect(createButton()).toBeDisabled();
  });

  it('names the time zone of the time range', async () => {
    render(
      <TestWrapper
        userContext={{
          user: { ...TEST_USER_ADMIN, preferences: { timezone: 'Asia/Tokyo' } },
          isLoading: false,
        }}
      >
        {wrapWithQueryProvider(wrapWithSnackbarProvider(<ExportDataset />))}
      </TestWrapper>
    );

    expect(await screen.findByText(/Times are in Asia\/Tokyo\./)).toBeVisible();
  });

  it('lets in a Grafana Admin without the org Admin role', async () => {
    render(
      <TestWrapper
        userContext={{
          user: { ...TEST_USER_VIEWER, isPMMAdmin: true },
          isLoading: false,
        }}
      >
        {wrapWithQueryProvider(wrapWithSnackbarProvider(<ExportDataset />))}
      </TestWrapper>
    );

    expect(await screen.findByTestId('create-dataset-form')).toBeVisible();
    expect(screen.queryByTestId('unauthorized')).not.toBeInTheDocument();
  });

  it("warns that the encryption password can't be recovered", async () => {
    renderForm();

    fireEvent.click(screen.getByLabelText(/^Encrypt the archive/));

    expect(await screen.findByTestId('dump-encryption-password')).toBeVisible();
    expect(
      screen.getByText(/PMM doesn't store this password and can't recover it/)
    ).toBeVisible();
  });
});
