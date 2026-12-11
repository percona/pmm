// Grafana saves a star through the user stars API, by uid or by the older
// numeric id, or through the collections API with the starsFromAPIServer feature.
const STAR_PATHS = [
  /\/api\/user\/stars\/dashboard\/(uid\/)?[^/]+$/,
  /\/apis\/collections\.grafana\.app\/[^/]+\/namespaces\/[^/]+\/stars\/[^/]+\/update\//,
];
const STAR_METHODS = ['POST', 'PUT', 'DELETE'];

const describeRequest = (input: RequestInfo | URL, init?: RequestInit) => {
  const isAddress = typeof input === 'string' || input instanceof URL;
  const url = isAddress ? String(input) : input.url;
  const method = init?.method ?? (isAddress ? 'GET' : input.method);

  return {
    pathname: new URL(url, window.location.origin).pathname,
    method: method.toUpperCase(),
  };
};

// Grafana fires no event when a dashboard is starred or unstarred, wherever
// that happens, so this watches the request that saves it.
export const watchDashboardStars = (onChange: () => void) => {
  const fetch = window.fetch.bind(window);

  window.fetch = async (input, init) => {
    const response = await fetch(input, init);
    const { pathname, method } = describeRequest(input, init);

    if (
      response.ok &&
      STAR_METHODS.includes(method) &&
      STAR_PATHS.some((path) => path.test(pathname))
    ) {
      onChange();
    }

    return response;
  };
};
