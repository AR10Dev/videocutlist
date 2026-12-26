import { DownloadControls } from "./DownloadControls";
import { createApiClient, resolveBrowserConfiguration } from "../../api";
import { useWorkspace } from "../../app/WorkspaceContext";
import { createExportDownload, downloadExport } from "./download";

export function OutputDownload(props: { jobId: string; position: number; name: string }) {
  const configuration = resolveBrowserConfiguration();
  const api = createApiClient(configuration);
  const { pending, error, download, cancel } = createExportDownload(useWorkspace().server, () =>
    downloadExport(
      api,
      `jobs/${encodeURIComponent(props.jobId)}/outputs/${props.position}`,
      props.name,
      configuration.authentication,
    ),
  );
  return (
    <div>
      <DownloadControls
        label={`Download output ${props.position + 1}`}
        buttonClass="btn btn-link"
        pending={pending()}
        error={error()}
        download={download}
        cancel={cancel}
      />
    </div>
  );
}
