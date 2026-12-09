import { describe, expect, it } from "vitest";
import { applyDmGuard, parseToolList, readDmGuard } from "./dm-guard-utils";

describe("readDmGuard", () => {
  it("defaults to off for missing config", () => {
    expect(readDmGuard(undefined)).toEqual({ enabled: false, allowedTools: [] });
    expect(readDmGuard({})).toEqual({ enabled: false, allowedTools: [] });
  });

  it("reads enabled flag and allowlist", () => {
    expect(readDmGuard({ dm_read_only: true, dm_allowed_tools: ["a", "b"] })).toEqual({
      enabled: true,
      allowedTools: ["a", "b"],
    });
  });

  it("treats a non-boolean value as enabled, matching the backend's fail-closed parse", () => {
    expect(readDmGuard({ dm_read_only: "yes" }).enabled).toBe(true);
  });

  it("drops non-string allowlist entries", () => {
    expect(readDmGuard({ dm_read_only: true, dm_allowed_tools: ["a", 1, null] }).allowedTools).toEqual(["a"]);
  });
});

describe("parseToolList", () => {
  it("splits on newlines and commas, trims, and de-duplicates", () => {
    expect(parseToolList(" a,b\n\n a \nc ")).toEqual(["a", "b", "c"]);
  });
  it("returns empty for blank input", () => {
    expect(parseToolList("  \n , ")).toEqual([]);
  });
});

describe("applyDmGuard", () => {
  it("preserves unrelated other_config keys", () => {
    const out = applyDmGuard({ prompt_mode: "task", tts_voice_id: "v" }, { enabled: true, allowedTools: [] });
    expect(out).toEqual({ prompt_mode: "task", tts_voice_id: "v", dm_read_only: true });
  });

  it("removes both keys when disabled", () => {
    const out = applyDmGuard(
      { prompt_mode: "task", dm_read_only: true, dm_allowed_tools: ["a"] },
      { enabled: false, allowedTools: ["a"] },
    );
    expect(out).toEqual({ prompt_mode: "task" });
  });

  it("writes the allowlist only when non-empty and clears a stale one", () => {
    expect(applyDmGuard({}, { enabled: true, allowedTools: ["x"] })).toEqual({
      dm_read_only: true,
      dm_allowed_tools: ["x"],
    });
    expect(applyDmGuard({ dm_allowed_tools: ["x"] }, { enabled: true, allowedTools: [] })).toEqual({
      dm_read_only: true,
    });
  });

  it("does not mutate its input", () => {
    const input = { dm_read_only: true };
    applyDmGuard(input, { enabled: false, allowedTools: [] });
    expect(input).toEqual({ dm_read_only: true });
  });
});
