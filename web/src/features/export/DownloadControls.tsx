import { Show, createEffect, createSignal } from "solid-js";

export function DownloadControls(props: {
  label: string;
  buttonClass: string;
  pending: boolean;
  error: string;
  disabled?: boolean;
  download: () => void;
  cancel: () => void;
}) {
  let trigger!: HTMLButtonElement;
  const [cancelFocused, setCancelFocused] = createSignal(false);
  createEffect(
    () => !props.pending && cancelFocused(),
    (finishedWhileFocused) => {
      if (finishedWhileFocused) trigger.focus();
    },
  );

  return (
    <>
      <button
        ref={(element) => (trigger = element)}
        class={`${props.buttonClass} aria-disabled:cursor-not-allowed aria-disabled:opacity-50`}
        type="button"
        disabled={props.disabled}
        aria-disabled={props.pending ? "true" : undefined}
        onClick={() => {
          if (!props.pending && !props.disabled) props.download();
        }}
      >
        {props.label}
      </button>
      <span role="status" class={props.pending ? "text-sm" : "sr-only"}>
        {props.pending ? "Downloading…" : ""}
      </span>
      <Show when={props.pending || cancelFocused()}>
        <button
          class="btn btn-ghost btn-sm"
          type="button"
          onFocus={() => setCancelFocused(true)}
          onBlur={() => setCancelFocused(false)}
          onClick={() => props.cancel()}
        >
          Cancel download
        </button>
      </Show>
      <Show when={props.error}>
        <p role="alert">{props.error}</p>
      </Show>
    </>
  );
}
