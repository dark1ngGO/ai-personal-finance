export async function fetchBackendVersion(signal: AbortSignal): Promise<string> {
  const response = await fetch('/api/health', { signal })
  if (!response.ok) {
    throw new Error('Backend is unavailable')
  }

  const health: unknown = await response.json()
  if (
    typeof health !== 'object' ||
    health === null ||
    !('status' in health) ||
    health.status !== 'ready' ||
    !('version' in health) ||
    typeof health.version !== 'string' ||
    health.version.trim() === ''
  ) {
    throw new Error('Invalid health response')
  }

  return health.version
}

const ciExperimentUnused = 1
