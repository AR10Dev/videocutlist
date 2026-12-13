import assert from "node:assert/strict";
import config from "bash-language-server/out/config.js";

// The Zod 4 patch must apply formatter defaults without overwriting environment settings.
assert.equal(config.getDefaultConfiguration().shfmt.path, "shfmt");
const options = { shfmt: { binaryNextLine: true } };
assert.deepEqual(config.InitializationOptionsSchema.parse(options), options);
