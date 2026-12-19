export type Profile = {
  id: string;
  server: string;
  library: string;
  exports: string;
  saved: boolean;
  auto: boolean;
};

export interface Bridge {
  Profiles(): Promise<Profile[]>;
  ChooseDirectory(exports: boolean): Promise<string>;
  Connect(profile: Profile, token: string): Promise<{ id: string; address: string; token: string }>;
  Disconnect(): Promise<void>;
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
