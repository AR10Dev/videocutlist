Unicode true
!include "x64.nsh"
Name "VideoCutList"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\VideoCutList"
RequestExecutionLevel user
SetCompressor /SOLID lzma
!define APP_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\VideoCutList"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "VideoCutList requires 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Section
  SetOutPath "$INSTDIR"
  File "/oname=VideoCutList.exe" "${APP}"
  File "/oname=LICENSE.txt" "../../LICENSE"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\VideoCutList.lnk" "$INSTDIR\VideoCutList.exe"
  WriteRegStr HKCU "${APP_KEY}" "DisplayName" "VideoCutList"
  WriteRegStr HKCU "${APP_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${APP_KEY}" "DisplayIcon" "$INSTDIR\VideoCutList.exe"
  WriteRegStr HKCU "${APP_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\VideoCutList.lnk"
  DeleteRegKey HKCU "${APP_KEY}"
  Delete "$INSTDIR\VideoCutList.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
