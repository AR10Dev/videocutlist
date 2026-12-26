import { createEffect, createSignal, onCleanup } from "solid-js";
import type { JSX } from "@solidjs/web";
import { Tooltip } from "@kobalte/core/tooltip";
import {
  ChevronsLeft,
  ChevronsRight,
  ListVideo,
  ListStart,
  LogIn,
  LogOut,
  Maximize,
  Pause,
  Play,
  SkipBack,
  SkipForward,
  Volume2,
  VolumeX,
} from "@lucide/solid";
import { segmentIncluded } from "../segments/model";
import { browserSupportsPreview, canStreamPreview } from "./model";
import { useWorkspace } from "../../app/WorkspaceContext";

type PlaybackButtonProps = {
  label: string;
  children: JSX.Element;
  variant?: "icon" | "play" | "marker";
  pressed?: boolean;
  disabled?: boolean;
  keyshortcuts?: string;
  control?: "in" | "out" | "selected";
  onClick: () => void;
};

const playbackStyles = {
  icon: "btn btn-sm btn-square btn-ghost",
  play: "btn btn-sm btn-primary btn-circle",
  marker: "btn btn-sm",
};

function PlaybackButton(props: PlaybackButtonProps) {
  return (
    <Tooltip placement="top" openDelay={120} closeDelay={0}>
      <Tooltip.Trigger
        class={playbackStyles[props.variant ?? "icon"]}
        type="button"
        aria-label={props.label}
        aria-pressed={props.pressed === undefined ? undefined : props.pressed ? "true" : "false"}
        data-control={props.control}
        aria-keyshortcuts={props.keyshortcuts}
        onClick={props.onClick}
        disabled={props.disabled}
      >
        {props.children}
        {props.variant === "marker" && props.label}
      </Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content class="z-50 rounded border border-base-content/18 bg-neutral px-2 py-[5px] text-xs text-neutral-content">
          {props.variant === "marker" ? `Shortcut: ${props.keyshortcuts}` : props.label}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip>
  );
}

export function PreviewPlayer() {
  const workspace = useWorkspace();
  const [volume, setVolume] = createSignal(1);
  let videoElement: HTMLVideoElement | undefined;
  onCleanup(() => {
    workspace.preview.pausePlayback();
    workspace.preview.setVideo(undefined);
  });

  const { step, shortcut } = workspace.editor;
  createEffect(
    () => workspace.settings.settings().playbackRate ?? 1,
    (rate) => {
      if (videoElement) {
        videoElement.defaultPlaybackRate = rate;
        videoElement.playbackRate = rate;
      }
    },
  );
  const togglePlayback = () => workspace.preview.togglePlayback();
  const fullscreen = () => {
    const request = !document.fullscreenElement
      ? videoElement?.requestFullscreen?.()
      : document.exitFullscreen?.();
    const unavailable = () =>
      workspace.editor.setEditorStatus(
        "Fullscreen is unavailable. Check your browser permissions.",
      );
    if (request) void request.catch(unavailable);
    else unavailable();
  };
  const jumpToCut = (direction: -1 | 1) => {
    const cuts = workspace.editor
      .present()
      .segments.filter(segmentIncluded)
      .sort((a, b) => a.startMs - b.startMs);
    const position = workspace.editor.playheadMs();
    const target =
      direction < 0
        ? cuts.findLast((cut) => cut.startMs < position)?.startMs
        : cuts.find((cut) => cut.startMs > position)?.startMs;
    workspace.editor.updateTimeline({
      playheadMs: target ?? (direction < 0 ? 0 : workspace.editor.duration()),
    });
  };
  const setVolumeValue = (value: number) => {
    setVolume(value);
    if (videoElement) videoElement.volume = value;
  };

  return (
    <div class="preview-player">
      <div class="preview-surface">
        {canStreamPreview() ? (
          <video
            ref={(element) => {
              videoElement = element;
              workspace.preview.setPreviewCenterMs(workspace.editor.playheadMs());
              workspace.preview.setVideo(element);
            }}
            playsinline
            muted={workspace.muted()}
            aria-label="Preview player"
            data-preview-offset={workspace.preview.diagnostics()?.offsetMs ?? 0}
            data-playback-observed={workspace.preview.playing() ? "playing" : "paused"}
            data-playback-ready={workspace.preview.ready()}
            data-playback-mode={workspace.preview.playbackMode()}
            data-playback-intent={workspace.preview.playbackIntent() ? "playing" : "paused"}
            onClick={workspace.preview.togglePlayback}
            onDblClick={fullscreen}
          />
        ) : null}
        {!canStreamPreview() && (
          <p class="preview-overlay" role="status">
            {browserSupportsPreview()
              ? "Preview unavailable. Check Settings → Media tools."
              : "Preview is unavailable in this browser."}{" "}
            Use the {shortcut("I")} and {shortcut("O")} keyboard shortcuts to set markers manually.
          </p>
        )}
        {workspace.preview.previewStatus() && (
          <p class="preview-overlay" role="status">
            {workspace.preview.previewStatus()}
          </p>
        )}
      </div>
      <div class="edit-deck">
        <div class="control-rail" role="group" aria-label="Editor controls">
          <div class="preview-controls">
            <span class="sr-only" role="status" aria-live="polite">
              {workspace.preview.playing()
                ? workspace.preview.playbackMode() === "whole-media"
                  ? "Playing whole media"
                  : workspace.preview.playbackMode() === "ordered-segments"
                    ? "Playing selected segments in order"
                    : workspace.preview.playbackMode() === "active-segment-loop"
                      ? "Looping selected segment"
                      : "Playing selected segment"
                : workspace.preview.playbackIntent()
                  ? "Preparing preview playback"
                  : "Preview paused"}
            </span>
            <div class="volume-control gap-1" role="group" aria-label="Preview audio">
              <PlaybackButton
                label={workspace.muted() ? "Unmute preview" : "Mute preview"}
                pressed={workspace.muted()}
                disabled={!canStreamPreview()}
                onClick={() => {
                  const muted = !workspace.muted();
                  workspace.setMuted(muted);
                  workspace.settings.saveSettings({ muted });
                }}
              >
                {workspace.muted() ? (
                  <VolumeX size={18} aria-hidden="true" />
                ) : (
                  <Volume2 size={18} aria-hidden="true" />
                )}
              </PlaybackButton>
              <input
                class="range range-xs w-18"
                type="range"
                aria-label="Preview volume"
                title="Preview volume"
                disabled={!canStreamPreview()}
                min="0"
                max="1"
                step="0.05"
                value={volume()}
                onInput={(event) => {
                  setVolumeValue(Number(event.currentTarget.value));
                  if (workspace.muted()) {
                    workspace.setMuted(false);
                    workspace.settings.saveSettings({ muted: false });
                  }
                }}
              />
            </div>
            <PlaybackButton label="Previous cut" onClick={() => jumpToCut(-1)}>
              <ChevronsLeft size={18} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton label="Previous frame" keyshortcuts="," onClick={() => step(-1)}>
              <SkipBack size={18} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton
              label={workspace.preview.playbackIntent() ? "Pause preview" : "Play preview"}
              variant="play"
              keyshortcuts="Space"
              disabled={!canStreamPreview()}
              onClick={togglePlayback}
            >
              {workspace.preview.playbackIntent() ? (
                <Pause size={22} aria-hidden="true" />
              ) : (
                <Play fill="currentColor" size={18} aria-hidden="true" />
              )}
            </PlaybackButton>
            <PlaybackButton label="Next frame" keyshortcuts="." onClick={() => step(1)}>
              <SkipForward size={18} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton label="Next cut" onClick={() => jumpToCut(1)}>
              <ChevronsRight size={18} aria-hidden="true" />
            </PlaybackButton>

            <PlaybackButton
              label="Set in"
              variant="marker"
              control="in"
              keyshortcuts={shortcut("I")}
              onClick={() => workspace.editor.startSegmentAt(workspace.preview.watchedPosition())}
            >
              <LogIn size={16} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton
              label="Set out"
              variant="marker"
              control="out"
              keyshortcuts={shortcut("O")}
              onClick={() =>
                workspace.editor.setMarker("outMs", workspace.preview.watchedPosition())
              }
            >
              <LogOut size={16} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton
              label="Play selected segment"
              control="selected"
              keyshortcuts={shortcut("P")}
              disabled={!workspace.editor.activeSegment() || !canStreamPreview()}
              onClick={() => workspace.preview.playActiveSegment(false)}
            >
              <ListStart size={18} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton
              label="Preview selected segments"
              keyshortcuts={shortcut("R")}
              disabled={!workspace.editor.present().segments.length || !canStreamPreview()}
              onClick={workspace.preview.playOrderedSegments}
            >
              <ListVideo size={18} aria-hidden="true" />
            </PlaybackButton>
            <PlaybackButton label="Fullscreen" disabled={!canStreamPreview()} onClick={fullscreen}>
              <Maximize size={17} aria-hidden="true" />
            </PlaybackButton>
          </div>
        </div>
      </div>
    </div>
  );
}
