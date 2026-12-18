import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";
import * as KeyValueStore from "effect/persistence/KeyValueStore";
import { recoveryKey, recoverySchema } from "./lifecycle";

const decodeDraft = Schema.decodeUnknownOption(
  Schema.fromJsonString(Schema.toCodecJson(recoverySchema)),
);
const isDraft = (raw: string | undefined): raw is string =>
  raw !== undefined && Option.getOrNull(decodeDraft(raw)) !== null;

const draftPrefix = `${recoveryKey}.draft.`;
const dismissedLegacyKey = `${recoveryKey}.dismissed-legacy`;

export function recoveryStorage() {
  let selected: { key: string; raw: string } | undefined;
  let owned: string | undefined;
  let recovered: typeof selected;

  const storage = (store: KeyValueStore.KeyValueStore) =>
    KeyValueStore.makeStringOnly({
      ...store,
      get: () =>
        Effect.gen(function* () {
          const keys = (yield* store.keys)
            .filter((key) => key.startsWith(draftPrefix))
            .sort((left, right) => right.localeCompare(left));
          for (const key of keys) {
            const raw = yield* store.get(key);
            if (isDraft(raw)) {
              selected = { key, raw };
              return raw;
            }
          }
          const raw = yield* store.get(recoveryKey);
          const dismissed = yield* store.get(dismissedLegacyKey);
          selected = raw !== dismissed && isDraft(raw) ? { key: recoveryKey, raw } : undefined;
          return selected?.raw;
        }),
      set: (_key, raw) =>
        Effect.gen(function* () {
          // The in-memory draft has already changed; a failed write must not target the old record.
          selected = undefined;
          // Immutable records make stale cross-tab cleanup safe without a compare/remove race.
          const key = `${draftPrefix}${String(Date.now()).padStart(16, "0")}.${crypto.randomUUID()}`;
          const replaced = recovered;
          yield* store.set(key, raw);
          const previous = owned;
          owned = key;
          selected = { key, raw };
          if (replaced?.key === recoveryKey) yield* store.set(dismissedLegacyKey, replaced.raw);
          else if (replaced && replaced.key !== previous) yield* store.remove(replaced.key);
          if (recovered === replaced) recovered = undefined;
          if (previous) yield* store.remove(previous);
        }),
      remove: () =>
        Effect.gen(function* () {
          const captured = selected;
          if (!captured) return;
          if (captured.key === recoveryKey) {
            // Older tabs may still replace the legacy slot; acknowledge only the exact draft read.
            yield* store.set(dismissedLegacyKey, captured.raw);
          } else {
            yield* store.remove(captured.key);
          }
          if (selected === captured) selected = undefined;
          if (recovered === captured) recovered = undefined;
          if (owned === captured.key) owned = undefined;
        }),
    });
  return {
    storage,
    isPending: () => selected !== undefined && selected !== recovered && selected.key !== owned,
    markRecovered: () => {
      recovered = selected;
    },
  };
}
