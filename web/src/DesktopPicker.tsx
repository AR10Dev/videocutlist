import { RegistryProvider } from "@effect/atom-solid";
import { Clapperboard, FolderOpen, HardDrive, Server, Trash2 } from "@lucide/solid";
import { createSignal, For, onSettled, Show, untrack } from "solid-js";
import { MediaTools } from "./features/settings/MediaTools";
import { App } from "./App";
import type { Bridge, Profile } from "./desktop";
import { createConfirmation } from "./components/ConfirmDialog";
import { applyAppearance } from "./features/settings/model";

const blank: Profile = { id: "", server: "", library: "", exports: "", auto: false, saved: false };

export function Desktop(props: { bridge: Bridge }) {
  const bridge = untrack(() => props.bridge);
  const [active, setActive] = createSignal("");
  const [recent, setRecent] = createSignal<Profile[]>([]);
  const [profile, setProfile] = createSignal(blank);
  const [remote, setRemote] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const [notice, setNotice] = createSignal("");
  const confirmation = createConfirmation();
  let token: HTMLInputElement | undefined;

  function select(p: Profile, server: boolean) {
    if (token) token.value = "";
    setError("");
    setNotice("");
    setRemote(server);
    setProfile(p);
  }
  function run(action: () => Promise<void>) {
    if (busy()) return;
    setBusy(true);
    setError("");
    action()
      .finally(() => setBusy(false))
      .catch((cause: unknown) => setError(cause instanceof Error ? cause.message : String(cause)));
  }
  async function connect(p: Profile) {
    const password = p.server ? (token?.value ?? "") : "";
    if (token) token.value = "";
    if (password && p.auto && !p.saved)
      throw new Error("Remember the token in the system keyring or turn off automatic startup.");
    const session = await bridge.Connect(p, password);
    window.VIDEOCUTLIST_CONFIG = {
      serverBaseUrl: session.address,
      authentication: { type: "bearer", token: session.token },
      desktop: {
        id: session.id,
        server: p.server,
        exports: session.exports,
        locations: session.locations,
        tools: session.tools,
      },
    };
    setActive(p.server || p.library);
  }
  function picker(startup: boolean) {
    return run(async () => {
      setActive("");
      delete window.VIDEOCUTLIST_CONFIG;
      select(blank, false);
      applyAppearance("system", window.matchMedia("(prefers-color-scheme: dark)").matches);
      await bridge.Disconnect();
      const list = await bridge.Profiles();
      setRecent(list);
      const preferred = startup && list.find((p) => p.auto);
      if (preferred) {
        select(preferred, !!preferred.server);
        await connect(preferred);
      }
    });
  }
  onSettled(() => {
    picker(true);
  });

  function chooseLibrary() {
    const current = profile();
    return run(async () => {
      const folder = await bridge.ChooseDirectory(false);
      if (folder && folder !== current.library)
        setProfile({ ...blank, library: folder, auto: current.auto });
    });
  }
  function verifyExports(restore: boolean) {
    const id = profile().id;
    setNotice("");
    run(async () => {
      if (
        restore &&
        !(await confirmation.confirm({
          title: "Verify restored exports?",
          message:
            "Only continue after restoring your trusted backup. Matching checksums will reconnect clips to this workspace, including expiry for temporary downloads.",
          action: "Verify exports",
        }))
      )
        return;
      await bridge.ExportOwnership(id, restore);
      setNotice(
        restore
          ? "Verified exports reconnected. Files without backup checksums remain unmanaged."
          : "Checksums prepared. Close the app and copy your workspace, media and export folders.",
      );
    });
  }
  function forget(p: Profile) {
    const selected = profile().id === p.id;
    return run(async () => {
      if (
        !(await confirmation.confirm({
          title: "Forget this workspace?",
          message:
            "Removes the recent entry and any saved token. Your projects and files stay where they are.",
          action: "Forget workspace",
        }))
      )
        return;
      await bridge.Forget(p.id);
      if (selected) select(blank, false);
      setRecent(await bridge.Profiles());
    });
  }

  return (
    <Show
      when={!active()}
      fallback={
        <RegistryProvider>
          <App workspace={active()} switchWorkspace={() => picker(false)} />
        </RegistryProvider>
      }
    >
      <main class="h-full overflow-auto bg-[var(--worktop)] px-8 py-10">
        <div class="mx-auto max-w-3xl">
          <header class="flex items-center gap-2 font-semibold">
            <Clapperboard class="text-primary" aria-hidden="true" />
            VideoCutList
          </header>
          <h1 class="my-6 text-3xl font-semibold tracking-tight">Where would you like to work?</h1>
          <div class="grid grid-cols-2 gap-3">
            <button
              type="button"
              class={`btn h-auto justify-start gap-3 p-4 ${!remote() ? "btn-primary" : ""}`}
              aria-pressed={remote() ? "false" : "true"}
              disabled={busy()}
              onClick={() => select(blank, false)}
            >
              <HardDrive aria-hidden="true" />
              This device
            </button>
            <button
              type="button"
              class={`btn h-auto justify-start gap-3 p-4 ${remote() ? "btn-primary" : ""}`}
              aria-pressed={remote() ? "true" : "false"}
              disabled={busy()}
              onClick={() => select(blank, true)}
            >
              <Server aria-hidden="true" />
              Connect to a server
            </button>
          </div>
          <form
            class="my-4 grid gap-4 rounded-box border border-base-300 bg-base-100 p-5"
            aria-busy={busy() ? "true" : "false"}
            onSubmit={(event) => {
              event.preventDefault();
              const current = profile();
              run(() => connect(current));
            }}
          >
            <Show
              when={remote()}
              fallback={
                <>
                  <p class="m-0 text-sm">
                    Edit offline. Each media folder has its own projects. Choose where to save clips
                    in Export.
                  </p>
                  <button
                    type="button"
                    class="btn h-auto justify-start p-3 text-left"
                    disabled={busy()}
                    onClick={chooseLibrary}
                  >
                    <FolderOpen size={17} aria-hidden="true" />
                    Media folder
                    <span
                      class="min-w-0 flex-1 truncate text-right font-normal"
                      title={profile().library}
                    >
                      {profile().library || "Choose…"}
                    </span>
                  </button>
                </>
              }
            >
              <p class="m-0 text-sm">
                Work with the server’s media and projects. Local files aren’t synced.
              </p>
              <label class="grid gap-1">
                Server URL
                <input
                  class="input w-full"
                  type="url"
                  placeholder="https://video.example.com"
                  required
                  pattern="https://.+"
                  value={profile().server}
                  disabled={busy()}
                  onInput={(event) => {
                    if (token) token.value = "";
                    setProfile({
                      ...profile(),
                      id: "",
                      server: event.currentTarget.value,
                      saved: false,
                    });
                  }}
                />
              </label>
              <label class="grid gap-1">
                Access token
                <input
                  class="input w-full"
                  type="password"
                  autocomplete="off"
                  ref={(el) => (token = el)}
                  placeholder={
                    profile().id && profile().saved
                      ? "Saved in system keyring"
                      : "Optional for public servers"
                  }
                  disabled={busy()}
                />
              </label>
              <label class="flex items-center gap-2">
                <input
                  type="checkbox"
                  class="checkbox checkbox-sm"
                  checked={profile().saved}
                  disabled={busy()}
                  onChange={(event) =>
                    setProfile({ ...profile(), saved: event.currentTarget.checked })
                  }
                />
                Remember token in system keyring
              </label>
            </Show>
            <Show when={error()}>
              <div role="alert" class="alert alert-error alert-soft wrap-anywhere">
                {error()}
              </div>
            </Show>
            <div class="flex items-center justify-between gap-4">
              <label class="flex items-center gap-2">
                <input
                  type="checkbox"
                  class="checkbox checkbox-sm"
                  checked={profile().auto}
                  disabled={busy()}
                  onChange={(event) =>
                    setProfile({ ...profile(), auto: event.currentTarget.checked })
                  }
                />
                Open automatically at startup
              </label>
              <button
                type="submit"
                class="btn btn-primary"
                disabled={busy() || (!remote() && !profile().library)}
              >
                {busy() ? "Please wait…" : remote() ? "Connect" : "Open workspace"}
              </button>
            </div>
          </form>
          <Show when={!remote()}>
            <details class="mb-3" open={!!error()}>
              <summary class="cursor-pointer font-medium">Media tools</summary>
              <MediaTools onReady={() => setError("")} />
            </details>
          </Show>
          <Show when={!remote() && profile().id}>
            <details>
              <summary>Backup and restore</summary>
              <p>
                Prepare export checksums before copying your files. After restoring the files to
                their original locations, verify them before opening the workspace.
              </p>
              <div class="flex flex-wrap gap-2">
                <button class="btn btn-sm" disabled={busy()} onClick={() => verifyExports(false)}>
                  Prepare checksums
                </button>
                <button class="btn btn-sm" disabled={busy()} onClick={() => verifyExports(true)}>
                  Verify restored exports
                </button>
              </div>
              <p role="status">{notice()}</p>
            </details>
          </Show>
          <Show when={recent().length > 0}>
            <h2>Recent workspaces</h2>
            <ul>
              <For each={recent()}>
                {(p) => (
                  <li class="flex items-center gap-2">
                    <button
                      class="btn btn-ghost min-w-0 flex-1 justify-start"
                      disabled={busy()}
                      onClick={() => select(p, !!p.server)}
                    >
                      {p.server ? (
                        <Server size={16} aria-hidden="true" />
                      ) : (
                        <HardDrive size={16} aria-hidden="true" />
                      )}
                      <span class="truncate">{p.server || p.library}</span>
                      <Show when={p.auto}>
                        <span class="text-xs font-normal">Default</span>
                      </Show>
                    </button>
                    <button
                      class="btn btn-ghost btn-square"
                      aria-label={`Forget ${p.server || p.library}`}
                      disabled={busy()}
                      onClick={() => forget(p)}
                    >
                      <Trash2 size={16} aria-hidden="true" />
                    </button>
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </div>
        <confirmation.View />
      </main>
    </Show>
  );
}
