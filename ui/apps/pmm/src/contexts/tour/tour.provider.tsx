import {
  FC,
  PropsWithChildren,
  useState,
  useCallback,
  useMemo,
  useEffect,
  useRef,
} from 'react';
import { TourProvider as ReactTourProvider, StepType } from '@reactour/tour';
import { TourContext } from './tour.context';
import { StepsMap, TourName } from './tour.context.types';
import { TourNavigation } from 'components/tour-navigation';
import { DRAWER_WIDTH } from 'components/sidebar/drawer/Drawer.constants';
import { waitForVisible } from 'utils/dom.utils';
import { useUpdateUserInfo } from 'hooks/api/useUser';
import { useUser } from 'contexts/user';
import { useSettings } from 'contexts/settings';
import { getProductTourSteps } from './steps/product.steps';
import { getAlertingTourSteps } from './steps/alerting.steps';
import { TourCloseButton } from 'components/tour-close-button';
import { useNavigation } from 'contexts/navigation';
import { useLocation } from 'react-router-dom';
import { INVESTIGATE_ALERT_PATH } from 'lib/constants';
import { useTheme } from '@mui/material/styles';

export const TourProvider: FC<PropsWithChildren> = ({ children }) => {
  const theme = useTheme();
  const { user } = useUser();
  const { settings } = useSettings();
  const [tourName, setTourName] = useState<TourName>('product');
  const { mutateAsync: updateUserInfoAsync } = useUpdateUserInfo();
  const { navTree, navOpen, setNavOpen } = useNavigation();
  const stepsMap = useMemo<StepsMap>(
    () => ({
      product: getProductTourSteps(user),
      alerting: getAlertingTourSteps(navTree),
    }),
    [user, navTree]
  );
  const [isOpen, setIsOpen] = useState(false);
  const [currentStep, setCurrentStep] = useState(0);
  const [steps, setSteps] = useState<StepType[]>([]);
  // Closing the tour re-runs the auto-start effect before the saved
  // completion reaches user.info, which would restart the tour.
  const alertingAutoStarted = useRef(false);
  const location = useLocation();

  const startTour = useCallback(
    async (tourName: TourName) => {
      const steps = stepsMap[tourName];

      if (!steps.length) {
        return;
      }

      if (!navOpen) {
        setNavOpen(true);
      }

      if (typeof steps[0].selector === 'string') {
        try {
          await waitForVisible(steps[0].selector);
        } catch {
          return;
        }
      }

      setTourName(tourName);
      setCurrentStep(0);
      setSteps(steps);
      setIsOpen(true);
    },
    [stepsMap, navOpen, setNavOpen]
  );

  const endTour = useCallback(async () => {
    try {
      if (tourName === 'alerting') {
        await updateUserInfoAsync({ alertingTourCompleted: true });
      } else if (tourName === 'product') {
        await updateUserInfoAsync({ productTourCompleted: true });
      }
    } catch {
      // The API client already shows the error; the tour must still close.
    }
    setIsOpen(false);
  }, [tourName, updateUserInfoAsync]);

  useEffect(() => {
    if (!isOpen) {
      return;
    }

    // Menu rows above the target (e.g. per-service dashboards) can load after
    // the tour opens; reactour only re-measures its highlight on resize.
    const frame = requestAnimationFrame(() =>
      window.dispatchEvent(new Event('resize'))
    );

    return () => cancelAnimationFrame(frame);
  }, [isOpen, navTree]);

  useEffect(() => {
    // The Alerts menu, and so the alerting tour, is incomplete until settings load.
    if (isOpen || !user?.info || !settings) {
      return;
    }

    if (
      !alertingAutoStarted.current &&
      !user.info.alertingTourCompleted &&
      location.pathname.includes('/alerting') &&
      // Whoever opens an alert from a notification came for that alert.
      !location.pathname.includes(INVESTIGATE_ALERT_PATH)
    ) {
      alertingAutoStarted.current = true;
      startTour('alerting');
    }
  }, [isOpen, location.pathname, user?.info, settings, startTour]);

  return (
    <TourContext.Provider
      value={{
        startTour,
        endTour,
      }}
    >
      {/* Conditionally render the provider since the defaultOpen property doesn't react on isOpen change */}
      {isOpen && (
        <ReactTourProvider
          defaultOpen
          steps={steps}
          currentStep={currentStep}
          setCurrentStep={setCurrentStep}
          onClickClose={endTour}
          onClickMask={() => {
            // Prevent tour from closing when clicking on backdrop
          }}
          position="right"
          components={{
            Badge: () => null,
            Close: () => <TourCloseButton endTour={endTour} />,
            Navigation: () => (
              <TourNavigation
                currentStep={currentStep}
                setCurrentStep={setCurrentStep}
                stepCount={steps.length}
                endTour={endTour}
              />
            ),
          }}
          styles={{
            maskArea: (props) => ({
              ...props,
              width: tourName === 'alerting' ? DRAWER_WIDTH - 22 : DRAWER_WIDTH,
              rx: Number(theme.shape.borderRadius),
            }),
            popover: (props) => ({
              ...props,
              padding: theme.spacing(2),
              backgroundColor: theme.palette.background.paper,
              borderRadius: theme.shape.borderRadius,
              boxShadow: theme.shadows[24],
              width: '480px',
              maxWidth: 'auto',
            }),
          }}
        >
          {/* Render outside of the main tree to keep the Grafana iframe from re-mounting */}
          <></>
        </ReactTourProvider>
      )}
      {children}
    </TourContext.Provider>
  );
};
