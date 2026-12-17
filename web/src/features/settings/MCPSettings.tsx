import { createEffect, For, Show } from "solid-js";
import { exportRanges } from "../export/summary";
import { useWorkspace } from "../../app/WorkspaceContext";

const permissionLabels: Record<string, string> = {
  "media:read": "Read media metadata",
  "projects:read": "Read projects",
  "projects:write": "Create and edit projects",
  "previews:create": "Create previews",
  "detection:run": "Run detection",
  "exports:prepare": "Prepare exports",
  "exports:run": "Run approved exports",
  "jobs:read": "Read job status",
  "jobs:cancel": "Cancel jobs",
  "exports:download": "Download exports",
};

const splitIDs = (value: string) => value.split(/[\s,]+/).filter(Boolean);

export function MCPSettings() {
  const {
    mcpDraftValue,
    updateMCPDraft,
    mcpSettings,
    mcpPending,
    mcpStatus,
    mcpLoadError,
    mcpLoading,
    loadMCPSettings,
    settingsPending,
    revealedMCPSecret,
    setMCPEnabled,
    createMCPCredential,
    approveExportProposal,
    revokeMCPCredential,
  } = useWorkspace().settings;
  const name = () => mcpDraftValue().name;
  const permissions = () => mcpDraftValue().permissions;
  const expiry = () => mcpDraftValue().expiry;
  const nonExpiringAcknowledged = () => mcpDraftValue().nonExpiringAcknowledged;
  const mediaScope = () => mcpDraftValue().mediaScope;
  const rootIDs = () => mcpDraftValue().rootIDs;
  const mediaIDs = () => mcpDraftValue().mediaIDs;
  const projectScope = () => mcpDraftValue().projectScope;
  const projectIDs = () => mcpDraftValue().projectIDs;
  const unattendedExports = () => mcpDraftValue().unattendedExports;
  let secretInput: HTMLInputElement | undefined;
  createEffect(revealedMCPSecret, (secret) => {
    if (!secret) return;
    const frame = requestAnimationFrame(() => {
      if (secretInput?.isConnected) secretInput.focus();
    });
    return () => cancelAnimationFrame(frame);
  });

  const updatePermission = (permission: string, checked: boolean) => {
    updateMCPDraft("permissions", (current) => {
      const next = checked
        ? [...new Set([...current, permission])]
        : current.filter((value) => value !== permission);
      if (permission === "projects:write" && checked && !next.includes("projects:read"))
        next.push("projects:read");
      return permission === "projects:read" && !checked
        ? next.filter((value) => value !== "projects:write")
        : next;
    });
  };

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const duration = expiry() === "1d" ? 1 : expiry() === "7d" ? 7 : 30;
    const never = expiry() === "never";
    createMCPCredential({
      name: name(),
      permissions: permissions(),
      mediaScope:
        mediaScope() === "roots"
          ? { kind: "roots", rootIds: rootIDs() }
          : mediaScope() === "media"
            ? { kind: "media", mediaIds: splitIDs(mediaIDs()) }
            : { kind: "all" },
      projectScope:
        projectScope() === "projects"
          ? { kind: "projects", projectIds: splitIDs(projectIDs()) }
          : { kind: "all" },
      expiresAt: never
        ? undefined
        : new Date(Date.now() + duration * 24 * 60 * 60 * 1000).toISOString(),
      allowNonExpiring: never ? nonExpiringAcknowledged() : false,
      unattendedExports: unattendedExports(),
    });
  };

  return (
    <section aria-labelledby="mcp-settings-heading">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 id="mcp-settings-heading" tabindex={-1}>
          MCP access
        </h3>
        <button
          class="btn btn-sm"
          type="button"
          disabled={settingsPending() || mcpLoading() || mcpPending()}
          onClick={() => void loadMCPSettings()}
        >
          Refresh MCP settings
        </button>
      </div>
      <Show when={mcpLoading()}>
        <p role="status">Loading MCP administration settings…</p>
      </Show>
      <Show when={mcpStatus()}>
        <p role="status">{mcpStatus()}</p>
      </Show>
      <Show when={mcpLoadError()}>
        <p role="alert">{mcpLoadError()}</p>
      </Show>
      <Show when={mcpSettings()}>
        {(settings) => (
          <>
            <div class="settings-pair mt-3 grid lg:grid-cols-2">
              <div>
                <label class="mb-2 font-semibold">
                  <input
                    class="toggle toggle-sm"
                    type="checkbox"
                    checked={settings().enabled}
                    disabled={settingsPending() || mcpLoading() || mcpPending()}
                    onChange={(event) => void setMCPEnabled(event.currentTarget.checked)}
                  />
                  Enable MCP
                </label>
                <p>
                  Disabled by default. Enabling MCP does not change the server listener, firewall,
                  or remote access.
                </p>
                <p>{settings().remoteAccessGuidance}</p>
              </div>
              <div>
                <h4 class="mb-2 text-sm font-semibold">Connection</h4>
                <p>
                  Endpoint: <code>{settings().endpoint}</code>
                </p>
                <p>
                  Send <code>Authorization: Bearer &lt;one-time-secret&gt;</code> with every MCP
                  request.
                </p>
                <p>{settings().clientCompatibility}</p>
              </div>
            </div>
            <Show when={revealedMCPSecret()}>
              <div
                class="alert alert-warning alert-soft my-3 flex flex-wrap items-center justify-between gap-2 [&>span]:min-w-0 [&>span]:wrap-anywhere"
                role="alert"
              >
                <div class="w-full">
                  <strong>Copy this secret now.</strong> It cannot be viewed again.
                  <input
                    class="input input-sm mt-2 w-full font-mono min-w-0"
                    aria-label="One-time MCP bearer secret"
                    readonly
                    value={revealedMCPSecret()}
                    ref={(element) => (secretInput = element)}
                    onFocus={(event) => event.currentTarget.select()}
                  />
                </div>
              </div>
            </Show>
            <form class="card card-border card-sm my-3" onSubmit={submit}>
              <div class="card-body">
                <h4 class="card-title">Create credential</h4>
                <div class="settings-pair grid gap-y-4 lg:grid-cols-2">
                  <div class="flex min-w-0 flex-col gap-3">
                    <label>
                      Credential name
                      <input
                        class="input input-sm w-full min-w-0"
                        required
                        maxlength="120"
                        value={name()}
                        onInput={(event) => updateMCPDraft("name", event.currentTarget.value)}
                      />
                    </label>
                    <fieldset class="fieldset">
                      <legend class="fieldset-legend">Permissions</legend>
                      <p class="label whitespace-normal">No permissions are selected by default.</p>
                      <For each={settings().permissions}>
                        {(permission) => (
                          <label>
                            <input
                              class="checkbox checkbox-sm"
                              type="checkbox"
                              checked={permissions().includes(permission)}
                              onChange={(event) =>
                                updatePermission(permission, event.currentTarget.checked)
                              }
                            />
                            {permissionLabels[permission] ?? permission} <code>{permission}</code>
                          </label>
                        )}
                      </For>
                    </fieldset>
                  </div>
                  <div class="flex min-w-0 flex-col gap-3">
                    <label>
                      Expiration
                      <select
                        class="select select-sm w-full min-w-0"
                        value={expiry()}
                        onChange={(event) => updateMCPDraft("expiry", event.currentTarget.value)}
                      >
                        <option value="1d">1 day</option>
                        <option value="7d">7 days</option>
                        <option value="30d">30 days</option>
                        <option value="never">Never expires</option>
                      </select>
                    </label>
                    <Show when={expiry() === "never"}>
                      <label>
                        <input
                          class="checkbox checkbox-warning checkbox-sm"
                          type="checkbox"
                          required
                          checked={nonExpiringAcknowledged()}
                          onChange={(event) =>
                            updateMCPDraft("nonExpiringAcknowledged", event.currentTarget.checked)
                          }
                        />
                        I understand that this credential remains valid until revoked.
                      </label>
                    </Show>
                    <label>
                      Media scope
                      <select
                        class="select select-sm w-full min-w-0"
                        value={mediaScope()}
                        onChange={(event) =>
                          updateMCPDraft("mediaScope", event.currentTarget.value)
                        }
                      >
                        <option value="all">All media</option>
                        <option value="roots">Selected configured roots</option>
                        <option value="media">Selected media IDs</option>
                      </select>
                    </label>
                    <Show when={mediaScope() === "roots"}>
                      <fieldset class="fieldset">
                        <legend class="fieldset-legend">Configured roots</legend>
                        <For
                          each={settings().roots}
                          fallback={<p class="label">No configured roots.</p>}
                        >
                          {(root) => (
                            <label>
                              <input
                                class="checkbox checkbox-sm"
                                type="checkbox"
                                checked={rootIDs().includes(root.id)}
                                onChange={(event) =>
                                  updateMCPDraft("rootIDs", (current) =>
                                    event.currentTarget.checked
                                      ? [...current, root.id]
                                      : current.filter((id) => id !== root.id),
                                  )
                                }
                              />
                              {root.label}
                            </label>
                          )}
                        </For>
                      </fieldset>
                    </Show>
                    <Show when={mediaScope() === "media"}>
                      <label>
                        Media IDs (comma or space separated)
                        <input
                          class="input input-sm w-full min-w-0"
                          required
                          value={mediaIDs()}
                          onInput={(event) => updateMCPDraft("mediaIDs", event.currentTarget.value)}
                        />
                      </label>
                    </Show>
                    <label>
                      Project scope
                      <select
                        class="select select-sm w-full min-w-0"
                        value={projectScope()}
                        onChange={(event) =>
                          updateMCPDraft("projectScope", event.currentTarget.value)
                        }
                      >
                        <option value="all">All projects</option>
                        <option value="projects">Selected project IDs</option>
                      </select>
                    </label>
                    <Show when={projectScope() === "projects"}>
                      <label>
                        Project IDs (comma or space separated)
                        <input
                          class="input input-sm w-full min-w-0"
                          required
                          value={projectIDs()}
                          onInput={(event) =>
                            updateMCPDraft("projectIDs", event.currentTarget.value)
                          }
                        />
                      </label>
                    </Show>
                    <label>
                      <input
                        class="checkbox checkbox-warning checkbox-sm"
                        type="checkbox"
                        checked={unattendedExports()}
                        onChange={(event) =>
                          updateMCPDraft("unattendedExports", event.currentTarget.checked)
                        }
                      />
                      Allow exports without in-app approval
                    </label>
                    <p class="control-help">
                      Unattended exports still require export permissions, validation, and
                      processing limits.
                    </p>
                    <div class="card-actions">
                      <button
                        class="btn btn-sm"
                        type="submit"
                        disabled={mcpPending() || mcpLoading()}
                      >
                        {mcpPending() ? "Creating…" : "Create credential"}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </form>
            <h4>Export proposals</h4>
            <Show
              when={settings().proposals.length > 0}
              fallback={<p>No export proposals are awaiting approval.</p>}
            >
              <ul aria-label="MCP export proposals">
                <For each={settings().proposals}>
                  {(proposal) => (
                    <li class="card card-border card-sm my-2">
                      <div class="card-body">
                        <div class="flex flex-wrap items-center gap-2">
                          <strong>Proposal {proposal.id}</strong>
                          <span
                            class={[
                              "badge badge-sm",
                              {
                                "badge-success": Boolean(proposal.approvedAt),
                                "badge-warning": !proposal.approvedAt,
                                "badge-error": !proposal.allowed,
                              },
                            ]}
                          >
                            {proposal.approvedAt
                              ? "approved"
                              : proposal.allowed
                                ? "pending"
                                : "blocked"}
                          </span>
                        </div>
                        <p>
                          Source:{" "}
                          {proposal.projectId
                            ? `Project ${proposal.projectId}`
                            : `Media ${proposal.mediaId}`}
                          <Show when={proposal.projectRevision > 0}>
                            {" "}
                            revision {proposal.projectRevision}
                          </Show>
                        </p>
                        <p>
                          Destination: {proposal.destinationId}; accuracy: {proposal.accuracy};
                          re-encoding: {proposal.requiresReencoding ? "yes" : "no"}
                        </p>
                        <p>Requesting credential: {proposal.credentialId}</p>
                        <p>Expires: {new Date(proposal.expiresAt).toLocaleString()}</p>
                        <ul class="list-disc pl-5">
                          <For each={proposal.snapshots}>
                            {(snapshot) => (
                              <li>
                                {snapshot.mediaLabel} ({snapshot.source.mediaId}) segments{" "}
                                {snapshot.item.segments
                                  .map(
                                    (segment) =>
                                      `${segment.startMs}–${segment.endMs} ms (${segment.included === false ? "excluded" : "included"})`,
                                  )
                                  .join(", ") || "none"}
                                ; container {snapshot.item.exportOptions.container ?? "mkv"};
                                strategy{" "}
                                {snapshot.item.exportOptions.cutStrategy ?? "stream_copy_preferred"}
                                <p>
                                  Selection: {snapshot.item.exportOptions.selection ?? "segments"};
                                  arrangement: {snapshot.item.exportOptions.mode ?? "merge"}
                                </p>
                                <p>
                                  Selected streams:{" "}
                                  {snapshot.item.exportOptions.streamIndexes?.join(", ") ||
                                    "automatic default selection"}
                                </p>
                                <p>
                                  Filename template:{" "}
                                  {snapshot.item.exportOptions.filenameTemplate ||
                                    "automatic unique cut filename"}
                                </p>
                                <p>
                                  Effective output ranges:{" "}
                                  {exportRanges(
                                    [...snapshot.item.segments],
                                    snapshot.item.exportOptions.selection ?? "segments",
                                    snapshot.source.durationMs,
                                  )
                                    .map((range) => `${range.startMs}–${range.endMs} ms`)
                                    .join(", ") || "none"}
                                </p>
                              </li>
                            )}
                          </For>
                        </ul>
                        <Show when={proposal.findings.length > 0}>
                          <ul class="list-disc pl-5" aria-label="Proposal findings">
                            <For each={proposal.findings}>
                              {(finding) => (
                                <li>
                                  {finding.severity}: {finding.code} — {finding.message}
                                </li>
                              )}
                            </For>
                          </ul>
                        </Show>
                        <Show when={!proposal.approvedAt && proposal.allowed}>
                          <div class="card-actions">
                            <button
                              class="btn btn-primary btn-sm"
                              type="button"
                              disabled={mcpPending() || mcpLoading()}
                              onClick={() => void approveExportProposal(proposal.id)}
                            >
                              Approve exact proposal
                            </button>
                          </div>
                        </Show>
                      </div>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
            <Show when={settings().proposalNextCursor}>
              <button
                class="btn btn-sm"
                type="button"
                disabled={settingsPending() || mcpLoading() || mcpPending()}
                onClick={() => void loadMCPSettings(undefined, settings().proposalNextCursor)}
              >
                Load more proposals
              </button>
            </Show>
            <h4>Credentials</h4>
            <Show when={settings().nextCursor}>
              <button
                class="btn btn-sm"
                type="button"
                disabled={settingsPending() || mcpLoading() || mcpPending()}
                onClick={() => void loadMCPSettings(settings().nextCursor)}
              >
                Load more credentials
              </button>
            </Show>
            <Show
              when={settings().credentials.length > 0}
              fallback={<p>No MCP credentials created.</p>}
            >
              <ul aria-label="MCP credentials">
                <For each={settings().credentials}>
                  {(credential) => (
                    <li class="card card-border card-sm">
                      <div class="card-body">
                        <div class="flex flex-wrap items-center gap-2">
                          <strong>{credential.name}</strong>
                          <span
                            class={[
                              "badge badge-sm",
                              {
                                "badge-success": credential.status === "active",
                                "badge-warning": credential.status === "expired",
                                "badge-error": credential.status === "revoked",
                              },
                            ]}
                          >
                            {credential.status}
                          </span>
                        </div>
                        <p>
                          Media scope: {credential.mediaScope.kind}
                          {credential.mediaScope.rootIds?.length
                            ? ` — roots: ${credential.mediaScope.rootIds.join(", ")}`
                            : ""}
                          {credential.mediaScope.mediaIds?.length
                            ? ` — media IDs: ${credential.mediaScope.mediaIds.join(", ")}`
                            : ""}
                        </p>
                        <p>
                          Project scope: {credential.projectScope.kind}
                          {credential.projectScope.projectIds?.length
                            ? ` — project IDs: ${credential.projectScope.projectIds.join(", ")}`
                            : ""}
                        </p>
                        <p>
                          Unattended exports:{" "}
                          {credential.unattendedExports
                            ? "allowed (no in-app approval)"
                            : "not allowed (in-app approval required)"}
                        </p>
                        <p>Token ID: {credential.tokenIdentifier}</p>
                        <p>Permissions: {credential.permissions.join(", ") || "none"}</p>
                        <p>
                          Expires:{" "}
                          {credential.expiresAt
                            ? new Date(credential.expiresAt).toLocaleString()
                            : "never"}
                        </p>
                        <p>
                          Last used:{" "}
                          {credential.lastUsedAt
                            ? new Date(credential.lastUsedAt).toLocaleString()
                            : "never"}
                        </p>
                        <Show when={credential.status === "active"}>
                          <div class="card-actions">
                            <button
                              class="btn btn-error btn-outline btn-sm"
                              type="button"
                              disabled={mcpPending() || mcpLoading()}
                              onClick={() => void revokeMCPCredential(credential.id)}
                            >
                              Revoke {credential.name}
                            </button>
                          </div>
                        </Show>
                      </div>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </>
        )}
      </Show>
    </section>
  );
}
