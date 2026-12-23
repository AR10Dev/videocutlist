import { expect, it } from "@effect/vitest";
import { acceptCandidates } from "./model";

it("appends accepted candidates without reordering existing cuts", () => {
  const segments = [
    { startMs: 800, endMs: 900 },
    { startMs: 400, endMs: 600 },
  ];
  const result = acceptCandidates(
    [
      {
        id: "one",
        projectId: "p",
        mediaId: "m",
        projectRevision: 1,
        startMs: 100,
        endMs: 200,
        source: "black",
      },
    ],
    { id: "p", mediaId: "m", revision: 1, segments },
    1000,
  );
  expect(result.segments.map((cut) => cut.startMs)).toEqual([800, 400, 100]);
  const project = { id: "p", mediaId: "m", revision: 1, segments };
  expect(acceptCandidates(result.accepted, project, 1000, 150).segments.at(-1)).toMatchObject({
    startMs: 0,
    endMs: 350,
  });
  expect(acceptCandidates(result.accepted, project, 1000, 250).skipped[0]?.reason).toBe("overlap");
});
