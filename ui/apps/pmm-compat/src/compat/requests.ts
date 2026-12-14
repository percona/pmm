export interface WatchedRequests {
  methods: string[];
  paths: RegExp[];
}

const describeRequest = (input: RequestInfo | URL, init?: RequestInit) => {
  const isAddress = typeof input === 'string' || input instanceof URL;
  const url = isAddress ? String(input) : input.url;
  const method = init?.method ?? (isAddress ? 'GET' : input.method);

  return {
    pathname: new URL(url, window.location.origin).pathname,
    method: method.toUpperCase(),
  };
};

// For changes Grafana saves without firing an event: calls onSuccess after
// each request that matches and succeeds.
export const watchRequests = (
  { methods, paths }: WatchedRequests,
  onSuccess: () => void
) => {
  const fetch = window.fetch.bind(window);
  const watchedMethods = methods.map((method) => method.toUpperCase());

  window.fetch = async (input, init) => {
    const response = await fetch(input, init);
    const { pathname, method } = describeRequest(input, init);

    if (
      response.ok &&
      watchedMethods.includes(method) &&
      paths.some((path) => path.test(pathname))
    ) {
      onSuccess();
    }

    return response;
  };
};
