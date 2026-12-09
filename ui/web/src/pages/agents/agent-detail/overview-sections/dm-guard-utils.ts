/** Pure helpers for the DM tool guard (other_config.dm_read_only / dm_allowed_tools). */

export interface DmGuardState {
  enabled: boolean;
  allowedTools: string[];
}

/**
 * Reads the DM guard from an agent's other_config bag.
 * Mirrors the backend's ParseDMToolGuard: default off, and a non-boolean
 * dm_read_only is treated as enabled (the backend fails closed on bad values).
 */
export function readDmGuard(otherConfig?: Record<string, unknown> | null): DmGuardState {
  const bag = otherConfig ?? {};
  const raw = bag.dm_read_only;
  const enabled = raw === undefined || raw === null ? false : raw === true || typeof raw !== "boolean";
  const tools = Array.isArray(bag.dm_allowed_tools)
    ? bag.dm_allowed_tools.filter((x): x is string => typeof x === "string")
    : [];
  return { enabled, allowedTools: tools };
}

/** Splits user input (newlines and/or commas) into trimmed, de-duplicated tool names. */
export function parseToolList(text: string): string[] {
  const seen = new Set<string>();
  for (const part of text.split(/[\n,]/)) {
    const name = part.trim();
    if (name) seen.add(name);
  }
  return [...seen];
}

/**
 * Returns a copy of the other_config bag with the DM guard applied.
 * Every unrelated key is preserved; when the guard is off both keys are removed
 * so the saved config matches the backend default instead of storing `false`.
 */
export function applyDmGuard(
  otherConfig: Record<string, unknown> | null | undefined,
  state: DmGuardState,
): Record<string, unknown> {
  const bag = { ...(otherConfig ?? {}) };
  if (!state.enabled) {
    delete bag.dm_read_only;
    delete bag.dm_allowed_tools;
    return bag;
  }
  bag.dm_read_only = true;
  if (state.allowedTools.length > 0) {
    bag.dm_allowed_tools = state.allowedTools;
  } else {
    delete bag.dm_allowed_tools;
  }
  return bag;
}
