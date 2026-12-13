import { Show, createEffect, createSignal } from "solid-js";

export function LoadMoreButton(props: {
  label: string;
  cursor: string | null | undefined;
  waiting: boolean;
  unavailable?: boolean;
  list: () => HTMLUListElement;
  onLoad: (cursor: string) => void;
}) {
  let button!: HTMLButtonElement;
  const [request, setRequest] = createSignal<{ cursor: string; offset: number }>();
  const unavailable = () => props.waiting || props.unavailable;
  createEffect(
    () => [props.cursor, props.waiting, request()] as const,
    ([cursor, waiting, pending]) => {
      if (!pending || waiting || cursor === pending.cursor) return;
      if (!cursor && document.activeElement === button) {
        const list = props.list();
        const item = list.children[pending.offset] ?? list.lastElementChild;
        (item?.querySelector("button") ?? list).focus();
      }
      setRequest(undefined);
    },
  );

  return (
    <Show when={props.cursor || request()}>
      <button
        ref={(element) => (button = element)}
        class="btn btn-ghost btn-sm aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
        type="button"
        aria-disabled={unavailable() ? "true" : undefined}
        onClick={() => {
          const cursor = props.cursor;
          if (!cursor || unavailable()) return;
          setRequest({ cursor, offset: props.list().children.length });
          props.onLoad(cursor);
        }}
      >
        {props.label}
      </button>
    </Show>
  );
}
