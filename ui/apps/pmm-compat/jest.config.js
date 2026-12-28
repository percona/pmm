// force timezone to UTC to allow tests to work regardless of local timezone
// generally used by snapshots, but can affect specific tests
process.env.TZ = 'UTC';

const {
  grafanaESModules,
  nodeModulesToTransform,
} = require('./.config/jest/utils');
// Jest configuration provided by Grafana scaffolding
const scaffold = require('./.config/jest.config');

// ESM-only packages that @grafana/data and @grafana/ui load, beyond the scaffold's list
const esModules = [
  ...grafanaESModules,
  '@wojtekmaj/date-utils',
  'get-user-locale',
  'marked',
  'memoize',
  'mimic-function',
  'react-calendar',
];

module.exports = {
  ...scaffold,
  // d3-color ships only .mjs files
  transform: {
    ...scaffold.transform,
    '^.+\\.mjs$': scaffold.transform['^.+\\.(t|j)sx?$'],
  },
  transformIgnorePatterns: [nodeModulesToTransform(esModules)],
};
