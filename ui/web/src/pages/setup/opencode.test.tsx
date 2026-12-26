import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { StepProvider } from "./step-provider";
import { StepModel } from "./step-model";
import type { ProviderData } from "@/types/provider";

const mocks = vi.hoisted(() => ({
  createProvider: vi.fn(),
  updateProvider: vi.fn(),
  httpGet: vi.fn(),
  httpPost: vi.fn(),
}));

vi.mock("@/hooks/use-ws", () => ({
  useHttp: () => ({ get: mocks.httpGet, post: mocks.httpPost, put: vi.fn(), delete: vi.fn() }),
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/pages/providers/hooks/use-providers", () => ({
  useProviders: () => ({
    providers: [],
    createProvider: mocks.createProvider,
    updateProvider: mocks.updateProvider,
  }),
}));

let root: Root;
let container: HTMLDivElement;
let cache: QueryClient;

const GO_BASE = "https://opencode.ai/inference/go/openai/v1";
const ZEN_BASE = "https://opencode.ai/inference/openai/v1";

function makeProvider(overrides: Partial<ProviderData> = {}): ProviderData {
  return {
    id: "prov-1",
    name: "opencode_go",
    display_name: "",
    provider_type: "opencode_go",
    api_base: GO_BASE,
    api_key: "***",
    enabled: true,
    created_at: "",
    updated_at: "",
    ...overrides,
  };
}

async function mount(node: React.ReactNode) {
  await act(async () => {
    root.render(<QueryClientProvider client={cache}>{node}</QueryClientProvider>);
  });
}

function inputByPlaceholder(placeholder: string): HTMLInputElement {
  const el = container.querySelector<HTMLInputElement>(`input[placeholder="${placeholder}"]`);
  if (!el) throw new Error(`Missing input placeholder: ${placeholder}`);
  return el;
}

function buttonByText(text: string): HTMLButtonElement {
  const el = Array.from(container.querySelectorAll("button")).find((b) => b.textContent?.includes(text));
  if (!el) throw new Error(`Missing button: ${text}`);
  return el as HTMLButtonElement;
}

async function setInputValue(input: HTMLInputElement, value: string) {
  await act(async () => {
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, "value")!.set!;
    setter.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}

/** Open the Radix Select and pick an option by its visible label. */
async function selectOption(label: string) {
  const trigger = container.querySelector<HTMLElement>('[data-slot="select-trigger"]');
  if (!trigger) throw new Error("Missing select trigger");
  // Radix Select opens on Enter/Space/ArrowDown keydown; pointer events are unreliable in jsdom.
  await act(async () => {
    trigger.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
  const item = Array.from(document.querySelectorAll<HTMLElement>('[role="option"]')).find(
    (el) => el.textContent === label,
  );
  if (!item) throw new Error(`Missing option: ${label}`);
  await act(async () => {
    item.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, button: 0 }));
    item.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  // Radix Select/Popper APIs missing in jsdom
  Element.prototype.hasPointerCapture = Element.prototype.hasPointerCapture ?? (() => false);
  Element.prototype.setPointerCapture = Element.prototype.setPointerCapture ?? (() => {});
  Element.prototype.releasePointerCapture = Element.prototype.releasePointerCapture ?? (() => {});
  Element.prototype.scrollIntoView = Element.prototype.scrollIntoView ?? (() => {});
  container = document.createElement("div");
  document.body.append(container);
  root = createRoot(container);
  cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  mocks.createProvider.mockReset().mockResolvedValue(makeProvider());
  mocks.updateProvider.mockReset().mockResolvedValue(undefined);
  mocks.httpGet.mockReset();
  mocks.httpPost.mockReset();
});

afterEach(async () => {
  await act(async () => root.unmount());
  cache.clear();
  container.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("StepProvider OpenCode packages", () => {
  it("creates opencode_go with the fixed subscription endpoint", async () => {
    await mount(<StepProvider onComplete={vi.fn()} />);
    await selectOption("OpenCode Go (Subscription)");
    await setInputValue(inputByPlaceholder("sk-..."), "sk-go-key");
    await act(async () => buttonByText("provider.create").click());
    expect(mocks.createProvider).toHaveBeenCalledWith(
      expect.objectContaining({
        provider_type: "opencode_go",
        api_base: GO_BASE,
        api_key: "sk-go-key",
      }),
    );
  });

  it("creates opencode_zen with the fixed pay-as-you-go endpoint", async () => {
    await mount(<StepProvider onComplete={vi.fn()} />);
    await selectOption("OpenCode Zen (Pay-as-you-go)");
    await setInputValue(inputByPlaceholder("sk-..."), "sk-zen-key");
    await act(async () => buttonByText("provider.create").click());
    expect(mocks.createProvider).toHaveBeenCalledWith(
      expect.objectContaining({
        provider_type: "opencode_zen",
        api_base: ZEN_BASE,
        api_key: "sk-zen-key",
      }),
    );
  });

  it("disables the api base input and clears the key when switching packages", async () => {
    await mount(<StepProvider onComplete={vi.fn()} />);
    await selectOption("OpenCode Go (Subscription)");
    const keyInput = inputByPlaceholder("sk-...");
    await setInputValue(keyInput, "sk-typed");
    // Switch to Zen — key must be cleared, api base fixed to the Zen endpoint
    await selectOption("OpenCode Zen (Pay-as-you-go)");
    expect((inputByPlaceholder("sk-...") as HTMLInputElement).value).toBe("");
    const baseInput = Array.from(container.querySelectorAll<HTMLInputElement>("input")).find(
      (el) => el.value === ZEN_BASE,
    );
    expect(baseInput).toBeDefined();
    expect(baseInput!.disabled).toBe(true);
    // Switch back to Go — still no stale key
    await selectOption("OpenCode Go (Subscription)");
    expect((inputByPlaceholder("sk-...") as HTMLInputElement).value).toBe("");
  });

  it("shows the fixed base when editing an existing opencode provider", async () => {
    const provider = makeProvider();
    await mount(<StepProvider existingProvider={provider} onComplete={vi.fn()} />);
    const baseInput = Array.from(container.querySelectorAll<HTMLInputElement>("input")).find(
      (el) => el.value === GO_BASE,
    );
    expect(baseInput).toBeDefined();
    expect(baseInput!.disabled).toBe(true);
    // Saving without a new key must not send api_key
    await act(async () => buttonByText("provider.update").click());
    expect(mocks.updateProvider).toHaveBeenCalledWith(
      provider.id,
      expect.not.objectContaining({ api_key: expect.anything() }),
    );
    expect(mocks.updateProvider).toHaveBeenCalledWith(
      provider.id,
      expect.objectContaining({ provider_type: "opencode_go", api_base: GO_BASE }),
    );
  });

  it("surfaces create errors", async () => {
    mocks.createProvider.mockRejectedValue(new Error("provider.errors.failedCreate"));
    await mount(<StepProvider onComplete={vi.fn()} />);
    await selectOption("OpenCode Go (Subscription)");
    await setInputValue(inputByPlaceholder("sk-..."), "sk-go-key");
    await act(async () => buttonByText("provider.create").click());
    expect(container.textContent).toContain("provider.errors.failedCreate");
  });
});

describe("StepModel provider switching", () => {
  function modelOption(id: string) {
    return { id, name: id };
  }

  it("drops a late Verify result and resets state when the provider changes", async () => {
    const go = makeProvider({ id: "p-go", provider_type: "opencode_go", api_base: GO_BASE });
    const zen = makeProvider({ id: "p-zen", name: "opencode_zen", provider_type: "opencode_zen", api_base: ZEN_BASE });

    mocks.httpGet.mockImplementation(async (url: string) => {
      if (url.includes("/models")) {
        return { models: [modelOption("gpt-5"), modelOption("kimi-k2")] };
      }
      return {};
    });
    // The Go verify stays in flight while the provider switches to Zen.
    let resolvePending!: (v: { valid: boolean }) => void;
    const pending = new Promise<{ valid: boolean }>((res) => { resolvePending = res; });
    mocks.httpPost.mockImplementation(() => pending);

    const onComplete = vi.fn();
    await mount(<StepModel provider={go} onComplete={onComplete} />);

    const combo = container.querySelector<HTMLInputElement>("input[placeholder]");
    expect(combo).toBeTruthy();
    await setInputValue(combo!, "gpt-5");
    await act(async () => buttonByText("model.verify").click());

    // Switch provider before the Go verify resolves.
    await mount(<StepModel provider={zen} onComplete={onComplete} />);
    // Model selection and any verified state from the Go package are gone.
    expect(container.querySelector<HTMLInputElement>("input[placeholder]")!.value).toBe("");
    expect(buttonByText("model.continue").disabled).toBe(true);

    // The late Go result must not enable Continue for the Zen provider.
    await act(async () => { resolvePending({ valid: true }); });
    expect(buttonByText("model.continue").disabled).toBe(true);
    expect(container.textContent).not.toContain("model.modelVerified");
  });

  it("enables Continue only for the current provider+model pair after Verify", async () => {
    const go = makeProvider({ id: "p-go", provider_type: "opencode_go", api_base: GO_BASE });

    mocks.httpGet.mockImplementation(async (url: string) => {
      if (url.includes("/models")) {
        return { models: [modelOption("gpt-5")] };
      }
      return {};
    });
    mocks.httpPost.mockResolvedValue({ valid: true });

    const onComplete = vi.fn();
    await mount(<StepModel provider={go} onComplete={onComplete} />);

    const combo = container.querySelector<HTMLInputElement>("input[placeholder]");
    await setInputValue(combo!, "gpt-5");
    expect(buttonByText("model.continue").disabled).toBe(true);

    await act(async () => buttonByText("model.verify").click());
    await vi.waitFor(() => {
      expect(buttonByText("model.continue").disabled).toBe(false);
    });
    expect(container.textContent).toContain("model.modelVerified");

    // Changing the model invalidates the verified pair.
    await setInputValue(combo!, "other-model");
    expect(buttonByText("model.continue").disabled).toBe(true);
  });
});
