export type CleanupStep = [name: string, cleanup: () => unknown];

// Runs every step even when one throws, then fails once naming each step that threw.
export const runCleanups = async (steps: CleanupStep[]) => {
  const failures: string[] = [];

  for (const [name, cleanup] of steps) {
    try {
      await cleanup();
    } catch (error) {
      failures.push(`${name}: ${error}`);
    }
  }

  if (failures.length > 0) throw new Error(`Cleanup failed:\n${failures.join('\n')}`);
};
