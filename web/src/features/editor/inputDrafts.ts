import type { Accessor } from "solid-js";
import type { ServerState } from "../../app/server";
import type * as Atom from "effect/reactivity/Atom";
import { parseTimecode } from "../preview/model";
import { validateSegmentLabel, type Segment } from "../segments/model";

type Boundary = "start" | "end";
type BoundaryText = Record<string, Partial<Record<Boundary, string>>>;

export type EditorInteraction = {
  selectedId: string | undefined;
  status: string;
  discardedMarks: boolean;
  boundaryDrafts: BoundaryText;
  boundaryErrors: BoundaryText;
  labelDrafts: Record<string, string>;
  labelErrors: Record<string, string>;
};

export function createInputDrafts(deps: {
  registry: ServerState["registry"];
  interactionAtom: Atom.Writable<EditorInteraction>;
  interaction: Accessor<EditorInteraction>;
  present: Accessor<{ segments: Segment[] }>;
  updateSegmentBoundary: (index: number, boundary: Boundary, value: number) => string | undefined;
  updateSegmentLabel: (index: number, label: string) => boolean;
  setEditorStatus: (message: string) => void;
}) {
  const {
    registry,
    interactionAtom,
    interaction,
    present,
    updateSegmentBoundary,
    updateSegmentLabel,
    setEditorStatus,
  } = deps;
  const setBoundaryDraft = (id: string, boundary: Boundary, draft: string | undefined) => {
    registry.update(interactionAtom, (value) => ({
      ...value,
      boundaryDrafts: {
        ...value.boundaryDrafts,
        [id]: { ...value.boundaryDrafts[id], [boundary]: draft },
      },
      boundaryErrors: {
        ...value.boundaryErrors,
        [id]: { ...value.boundaryErrors[id], [boundary]: undefined },
      },
    }));
  };
  const cancelBoundary = (id: string, boundary: Boundary) =>
    setBoundaryDraft(id, boundary, undefined);
  const confirmBoundary = (id: string, boundary: Boundary) => {
    const draft = interaction().boundaryDrafts[id]?.[boundary];
    if (draft === undefined) return;
    const index = present().segments.findIndex((segment) => segment.id === id);
    if (index < 0) return;
    const value = parseTimecode(draft);
    const message =
      value === undefined
        ? "Enter a timecode like 00:01.500."
        : updateSegmentBoundary(index, boundary, value);
    if (!message) {
      cancelBoundary(id, boundary);
      return;
    }
    registry.update(interactionAtom, (state) => ({
      ...state,
      boundaryErrors: {
        ...state.boundaryErrors,
        [id]: { ...state.boundaryErrors[id], [boundary]: message },
      },
    }));
    return message;
  };
  const editLabelDraft = (id: string, label: string) => {
    const index = present().segments.findIndex((segment) => segment.id === id);
    if (index < 0) return;
    const error = validateSegmentLabel(label);
    registry.update(interactionAtom, (value) => {
      const labelErrors = { ...value.labelErrors };
      if (error) labelErrors[id] = error;
      else delete labelErrors[id];
      return { ...value, labelErrors, labelDrafts: { ...value.labelDrafts, [id]: label } };
    });
    if (error) setEditorStatus(error);
    else updateSegmentLabel(index, label);
  };
  const commitLabelDraft = (id: string) => {
    if (validateSegmentLabel(interaction().labelDrafts[id] ?? "")) return;
    registry.update(interactionAtom, (value) => {
      const labelDrafts = { ...value.labelDrafts };
      delete labelDrafts[id];
      return { ...value, labelDrafts };
    });
  };

  return { setBoundaryDraft, cancelBoundary, confirmBoundary, editLabelDraft, commitLabelDraft };
}
