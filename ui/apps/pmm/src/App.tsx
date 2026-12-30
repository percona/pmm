import { LocalizationProvider } from '@mui/x-date-pickers';
import { AdapterDateFns } from '@mui/x-date-pickers/AdapterDateFnsV3';
import {
  NotistackMuiSnackbar,
  ThemeContextProvider,
  pmmThemeOptions,
} from '@percona/peak-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeClass } from 'components/theme-class';
import { CustomContentProps, SnackbarProvider } from 'notistack';
import type { ComponentType } from 'react';
import { RouterProvider } from 'react-router-dom';
import router from './router';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: false,
    },
  },
});

const App = () => {
  return (
    <ThemeContextProvider themeOptions={pmmThemeOptions}>
      <ThemeClass />
      <LocalizationProvider dateAdapter={AdapterDateFns}>
        <SnackbarProvider
          maxSnack={3}
          preventDuplicate
          // NOTE: using custom components disables notistack's custom actions, as per docs: https://notistack.com/features/basic#actions
          // If we need actions, we can add them to our custom component via useSnackbar(): https://notistack.com/features/customization#custom-component
          Components={{
            success: NotistackMuiSnackbar as ComponentType<CustomContentProps>,
            error: NotistackMuiSnackbar as ComponentType<CustomContentProps>,
            info: NotistackMuiSnackbar as ComponentType<CustomContentProps>,
            warning: NotistackMuiSnackbar as ComponentType<CustomContentProps>,
          }}
          // Render the snackbar on the right side of the screen to not interfere with navigation
          anchorOrigin={{ horizontal: 'right', vertical: 'bottom' }}
        >
          <QueryClientProvider client={queryClient}>
            <RouterProvider router={router} />
          </QueryClientProvider>
        </SnackbarProvider>
      </LocalizationProvider>
    </ThemeContextProvider>
  );
};

export default App;
