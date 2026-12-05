import Autocomplete from '@mui/material/Autocomplete';
import { FC, useMemo, useState } from 'react';
import {
  ServiceInput,
  ServiceOption as ServiceOptionComponent,
} from './components';
import {
  getClusterSelectionState,
  getServiceIds,
  getServiceOptions,
  isServiceOptionDisabled,
  toggleClusterServices,
} from './ServicesAutocompleteInput.utils';
import {
  ServiceOption,
  ServicesAutocompleteInputProps,
} from './ServicesAutocompleteInput.types';
import ServiceTags from './components/ServiceTags';
import { sharedTechnology } from 'pages/rta/components/technology';

const ServicesAutocompleteInput: FC<ServicesAutocompleteInputProps> = ({
  disabled = false,
  serviceIds,
  onServiceIdsChange,
  inputProps,
  tagPresentation = 'label',
  singleTechnology = false,
  'data-testid': testId,
  ...props
}) => {
  const [isOpen, setIsOpen] = useState(false);
  // MUI reports only highlights the user makes, so this holds the cluster toggle's Space to them; the
  // highlighted row itself is read from aria-activedescendant, which MUI also moves on its own.
  const [keyboardHighlightId, setKeyboardHighlightId] = useState<string | null>(
    null
  );
  const services = 'sessions' in props ? props.sessions : props.services;
  const serviceOptions = useMemo(() => getServiceOptions(services), [services]);
  const selectedServices = useMemo(
    () => serviceOptions.filter((option) => serviceIds?.includes(option.id)),
    [serviceOptions, serviceIds]
  );
  // One view of live queries cannot mix engines, so the first pick fixes the technology.
  const selectedTechnology = useMemo(
    () =>
      singleTechnology
        ? sharedTechnology(
            selectedServices
              .filter((option) => option.type === 'service')
              .map((option) => option.serviceType)
          )
        : undefined,
    [singleTechnology, selectedServices]
  );
  const isOptionDisabled = (option: ServiceOption) =>
    isServiceOptionDisabled(option, selectedTechnology, singleTechnology);

  const handleServiceChange = (
    _event: React.SyntheticEvent,
    value: ServiceOption[]
  ) => {
    const serviceIds = getServiceIds(value);
    onServiceIdsChange(serviceIds);
  };

  const handleClusterToggle = (clusterOption: ServiceOption) => {
    const newSelection = toggleClusterServices(
      clusterOption,
      serviceOptions,
      selectedServices
    );
    const serviceIds = getServiceIds(newSelection);
    onServiceIdsChange(serviceIds);
  };

  // The keyboard never reaches the cluster row's onClick (MUI's Enter drops cluster options, see
  // getServiceIds); Space toggles an arrow-key row only while the search is empty, else types a space.
  const handleKeyDown = (
    event: React.KeyboardEvent<HTMLDivElement> & {
      defaultMuiPrevented?: boolean;
    }
  ) => {
    if (event.key !== 'Enter' && event.key !== ' ') {
      return;
    }

    const input = event.target as HTMLInputElement;
    const activeId = input.getAttribute('aria-activedescendant');
    const optionId = activeId
      ? input.ownerDocument.getElementById(activeId)?.dataset.optionId
      : undefined;
    const option = serviceOptions.find(({ id }) => id === optionId);

    if (
      !isOpen ||
      !option ||
      option.type !== 'cluster' ||
      isOptionDisabled(option)
    ) {
      return;
    }

    if (
      event.key === ' ' &&
      (keyboardHighlightId !== option.id || input.value !== '')
    ) {
      return;
    }

    // Stops MUI from also running its selection for Enter and from inserting a space.
    event.defaultMuiPrevented = true;
    event.preventDefault();

    handleClusterToggle(option);
  };

  return (
    <Autocomplete
      multiple
      open={isOpen}
      onOpen={() => setIsOpen(true)}
      onClose={() => {
        setIsOpen(false);
        setKeyboardHighlightId(null);
      }}
      options={serviceOptions}
      value={selectedServices}
      onChange={handleServiceChange}
      onHighlightChange={(_event, option, reason) =>
        setKeyboardHighlightId(
          option && reason === 'keyboard' ? option.id : null
        )
      }
      onKeyDown={handleKeyDown}
      getOptionLabel={(option) => option.label}
      // A cluster spanning technologies has no serviceType to derive its group from.
      // Technologies without a label, such as PostgreSQL in the Advisors picker, get no header.
      groupBy={
        serviceOptions.some((option) => option.technology)
          ? (option) => option.technology
          : undefined
      }
      getOptionDisabled={isOptionDisabled}
      isOptionEqualToValue={(option, value) => option.id === value.id}
      disableCloseOnSelect
      limitTags={2}
      renderInput={(params) => (
        <ServiceInput
          {...params}
          hasSelectedServices={selectedServices.length > 0}
          isOpen={isOpen}
          {...inputProps}
        />
      )}
      renderTags={(value, getTagProps) => (
        <ServiceTags
          value={value}
          getTagProps={getTagProps}
          tagPresentation={tagPresentation}
        />
      )}
      renderOption={(props, option, { selected }) => (
        <ServiceOptionComponent
          {...props}
          key={option.id}
          data-option-id={option.id}
          option={option}
          selected={selected}
          disabled={isOptionDisabled(option)}
          clusterSelectionState={
            option.type === 'cluster'
              ? getClusterSelectionState(
                  option,
                  serviceOptions,
                  selectedServices
                )
              : undefined
          }
          onClusterToggle={handleClusterToggle}
        />
      )}
      disabled={disabled || serviceOptions.length === 0}
      data-testid={testId}
      // Keeps the one-line 'label' summary from growing into the toolbar; the 'tags' chip row
      // is meant to wrap.
      sx={
        tagPresentation === 'label'
          ? { '& .MuiAutocomplete-inputRoot': { flexWrap: 'nowrap' } }
          : undefined
      }
    />
  );
};

export default ServicesAutocompleteInput;
