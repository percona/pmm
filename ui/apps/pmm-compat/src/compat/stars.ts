import type { WatchedRequests } from './requests';

// Grafana saves a star through the user stars API, by uid or by the older
// numeric id, or through the collections API with the starsFromAPIServer feature.
export const DASHBOARD_STAR_REQUESTS: WatchedRequests = {
  methods: ['POST', 'PUT', 'DELETE'],
  paths: [
    /\/api\/user\/stars\/dashboard\/(uid\/)?[^/]+$/,
    /\/apis\/collections\.grafana\.app\/[^/]+\/namespaces\/[^/]+\/stars\/[^/]+\/update\//,
  ],
};
