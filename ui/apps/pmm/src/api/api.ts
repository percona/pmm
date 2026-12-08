import axios from 'axios';
import applyCaseMiddleware from 'axios-case-converter';
import { AI_GOVERNANCE_API_URL } from 'lib/constants';

export const api = applyCaseMiddleware(
  axios.create({
    baseURL: '/v1/',
  })
);

export const grafanaApi = axios.create({
  baseURL: '/graph/api/',
});

// No case converter: approval arguments are shown with the keys the agent sent.
export const aiGovernanceApi = axios.create({
  baseURL: AI_GOVERNANCE_API_URL,
});
