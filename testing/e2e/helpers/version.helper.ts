import ServerApi, { PmmVersion } from '@api/server.api';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

let cachedVersion: Promise<PmmVersion> | undefined;

// The versionGate auto fixture runs before beforeEach hooks, so it cannot rely on a hook such as
// HaClusterHelper.ensureServing to have waited out a leader election first.
const waitForServerVersion = async (serverApi: ServerApi): Promise<PmmVersion> => {
  let version: PmmVersion | undefined;

  await expect(async () => {
    version = await serverApi.getPmmVersion();
  }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });

  return version as PmmVersion;
};

// One lookup per worker process: the promise is cached, so parallel tests share the same
// in-flight call instead of each hitting the server. A failed lookup is not cached, otherwise
// one transient error would fail every gated test in the worker.
export const getServerVersion = (serverApi: ServerApi): Promise<PmmVersion> => {
  cachedVersion ??= waitForServerVersion(serverApi).catch((error: unknown) => {
    cachedVersion = undefined;

    throw error;
  });

  return cachedVersion;
};

export const serverVersionBelow = (
  version: { major: number; minor: number; patch: number },
  minVersion: string,
): boolean => {
  const [major, minor, patch] = minVersion.split('.').map(Number);
  if (version.major !== major) return version.major < major;
  if (version.minor !== minor) return version.minor < minor;

  return version.patch < patch;
};
