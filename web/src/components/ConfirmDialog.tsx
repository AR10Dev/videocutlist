import {
  createContext,
  createEffect,
  createSignal,
  createUniqueId,
  onCleanup,
  useContext,
} from "solid-js";

type Confirmation = { title: string; message: string; action: string };
type Confirm = (decision: Confirmation) => Promise<boolean>;
const ConfirmationContext = createContext<Confirm>();

export const discardChanges: Confirmation = {
  title: "Discard unsaved changes?",
  message: "Changes since the last save will be lost.",
  action: "Discard changes",
};

export function createConfirmation() {
  const [decision, setRequest] = createSignal<Confirmation>();
  let resolve: ((accepted: boolean) => void) | undefined;
  const finish = (accepted: boolean) => {
    const complete = resolve;
    resolve = undefined;
    setRequest(undefined);
    complete?.(accepted);
  };
  onCleanup(() => finish(false));
  const confirm: Confirm = (next) => {
    if (resolve) return Promise.resolve(false);
    return new Promise<boolean>((complete) => {
      resolve = complete;
      setRequest(next);
    });
  };
  const View = () => {
    const id = createUniqueId();
    let dialog: HTMLDialogElement | undefined;
    createEffect(decision, (request) => {
      if (request) dialog?.showModal();
    });

    return (
      <dialog
        ref={(element) => (dialog = element)}
        class="modal"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-description`}
        onClose={(event) => {
          const dialog = event.currentTarget;
          const accepted = dialog.returnValue === "accept";
          dialog.returnValue = "";
          finish(accepted);
        }}
      >
        <div class="modal-box">
          <h2 id={`${id}-title`} class="text-lg font-bold">
            {decision()?.title}
          </h2>
          <p id={`${id}-description`} class="py-4">
            {decision()?.message}
          </p>
          <form method="dialog" class="modal-action">
            <button class="btn" type="submit" value="cancel" autofocus>
              Cancel
            </button>
            <button class="btn btn-primary" type="submit" value="accept">
              {decision()?.action}
            </button>
          </form>
        </div>
      </dialog>
    );
  };
  return { confirm, View };
}

export const ConfirmationProvider = ConfirmationContext;

export function useConfirmation() {
  const confirm = useContext(ConfirmationContext);
  if (!confirm) throw new Error("ConfirmationProvider is missing.");
  return confirm;
}
