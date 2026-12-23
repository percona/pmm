// force timezone to UTC to allow tests to work regardless of local timezone
// generally used by snapshots, but can affect specific tests
process.env.TZ = 'UTC';

const {
  grafanaESModules,
  nodeModulesToTransform,
} = require('./.config/jest/utils');

// Jest configuration provided by Grafana scaffolding
const baseConfig = require('./.config/jest.config');

module.exports = {
  ...baseConfig,
  transform: {
    ...baseConfig.transform,
    // d3-color, loaded by @grafana/data, ships its entry point as .mjs
    '^.+\\.mjs$': baseConfig.transform['^.+\\.(t|j)sx?$'],
  },
  // @grafana/data loads marked, which ships only as an ES module
  transformIgnorePatterns: [
    nodeModulesToTransform([...grafanaESModules, 'marked']),
  ],
};
