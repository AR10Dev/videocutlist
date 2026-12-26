export type Profile = {
  id: string;
  server: string;
  library: string;
  exports: string;
  saved: boolean;
  auto: boolean;
};

type ExportLocation = { id: string; folder: string; subfolder: string };

export type MediaToolsStatus = {
  source: "system" | "custom" | "bundled";
  paths: { ffmpeg: string; ffprobe: string };
  versions: { ffmpeg: string; ffprobe: string };
  missing: string[];
};

export type DesktopWorkspace = Pick<Profile, "id" | "server" | "exports"> & {
  locations: ExportLocation[];
  tools: MediaToolsStatus | null;
};

export interface Bridge {
  Profiles(): Promise<Profile[]>;
  MediaTools(source: string): Promise<MediaToolsStatus | null>;
  OpenToolsFolder(): Promise<void>;
  ChooseDirectory(exports: boolean): Promise<string>;
  Connect(
    profile: Profile,
    token: string,
  ): Promise<Omit<DesktopWorkspace, "server"> & { address: string; token: string }>;
  AddExportLocation(workspace: string, name: string): Promise<ExportLocation>;
  OpenOutputFolder(workspace: string, jobId: string): Promise<void>;
  SourceFolder(workspace: string, mediaId: string): Promise<string>;
  Disconnect(): Promise<void>;
  ExportOwnership(id: string, restore: boolean): Promise<void>;
  Forget(id: string): Promise<void>;
  Download(id: string, path: string, name: string): Promise<void>;
  CancelDownload(id: string): Promise<void>;
  SaveCutList(name: string, content: string): Promise<void>;
}

declare global {
  interface Window {
    go?: { desktop?: { Bridge?: Bridge } };
  }
}

export function desktopBridge() {
  return window.go?.desktop?.Bridge;
}
