import { useGrafana } from 'contexts/grafana';
import { useCallback, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { isGrafanaPath } from './uiState';

// Opens a router path in this PMM tab. The function is stable, so navigation doesn't re-register the tools that use it.
export const useOpenPath = () => {
  const navigate = useNavigate();
  const { frameRef, isFrameLoaded } = useGrafana();
  const current = useRef({ navigate, frameRef, isFrameLoaded });
  current.current = { navigate, frameRef, isFrameLoaded };

  return useCallback((path: string) => {
    const { navigate, frameRef, isFrameLoaded } = current.current;
    navigate(path);
    // An open Grafana frame only gets a location replace, which QAN ignores for its
    // filter_by and query_selected parameters, so the frame is reloaded at the target.
    const frame = frameRef?.current;
    if (isFrameLoaded && frame && isGrafanaPath(path.split(/[?#]/)[0])) {
      frame.src = path;
    }
  }, []);
};
