import { DownloadControls } from "./DownloadControls";
import { createApiClient, resolveBrowserConfiguration } from "../../api";
import { useWorkspace } from "../../app/WorkspaceContext";
import { createExportDownload, downloadExport } from "./download";

export function BatchDownload(props: { batchId: string; outputCount: number }) {
  const configuration = resolveBrowserConfiguration();
  const api = createApiClient(configuration);
  const { pending, error, download, cancel } = createExportDownload(useWorkspace().server, () =>
    downloadExport(
      api,
      `batches/${encodeURIComponent(props.batchId)}/download`,
      "videocutlist-clips.zip",
      configuration.authentication,
    ),
  );
  return (
    <div class="controls">
      <DownloadControls
        label="Download all clips"
        buttonClass="btn btn-sm"
        pending={pending()}
        error={error()}
        disabled={props.outputCount < 2}
        download={download}
        cancel={cancel}
      />
    </div>
  );
}
