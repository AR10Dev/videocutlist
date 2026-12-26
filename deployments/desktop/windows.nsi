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

!macro CheckPath path
  System::Call 'kernel32::GetFileAttributesW(w "${path}") i.r0 ?e'
  Pop $1
  ${If} $0 == -1
    ${If} $1 != 2 ; file not found
    ${AndIf} $1 != 3 ; path not found
      Goto blocked
    ${EndIf}
  ${Else}
    IntOp $1 $0 & 0x400 ; FILE_ATTRIBUTE_REPARSE_POINT
    IntCmp $1 0 +2
    Goto blocked
    IntOp $1 $0 & 0x10 ; FILE_ATTRIBUTE_DIRECTORY
    ${If} $1 == 0
      System::Call 'kernel32::CreateFileW(w "${path}", i 0x40000000, i 0, p 0, i 3, i 0, p 0) p.r1'
      ${If} $1 == -1
        Goto blocked
      ${EndIf}
      System::Call 'kernel32::CloseHandle(p r1)'
    ${EndIf}
  ${EndIf}
!macroend

!macro CheckInstallation
  !insertmacro CheckPath "$INSTDIR"
  !insertmacro CheckPath "$INSTDIR\tools"
  !insertmacro CheckPath "$INSTDIR\tools\source"
  !insertmacro CheckPath "$INSTDIR\VideoCutList.exe"
  !insertmacro CheckPath "$INSTDIR\tools\ffmpeg.exe"
  !insertmacro CheckPath "$INSTDIR\tools\ffprobe.exe"
  Goto ready
  blocked:
    MessageBox MB_ICONSTOP "Close VideoCutList and its media tools. Check that the installation folders are writable and not links, then retry." /SD IDOK
    SetErrorLevel 1
    Abort
  ready:
!macroend

Section
  !insertmacro CheckInstallation
  SetOutPath "$INSTDIR"
  File "/oname=VideoCutList.exe" "${APP}"
  File "/oname=LICENSE.txt" "../../LICENSE"
  SetOutPath "$INSTDIR\tools"
  File "${TOOLS}/ffmpeg.exe"
  File "${TOOLS}/ffprobe.exe"
  File "${TOOLS}/NOTICE.txt"
  File "${TOOLS}/FFmpeg-COPYING.txt"
  File "${TOOLS}/FFmpeg-LICENSE.md"
  File "${TOOLS}/x264-COPYING.txt"
  SetOutPath "$INSTDIR\tools\source"
  File "${TOOLS}/source/build-media-tools.sh"
  File "${TOOLS}/source/ffmpeg.tar.xz"
  File "${TOOLS}/source/x264.tar.xz"
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\VideoCutList.lnk" "$INSTDIR\VideoCutList.exe"
  WriteRegStr HKCU "${APP_KEY}" "DisplayName" "VideoCutList"
  WriteRegStr HKCU "${APP_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${APP_KEY}" "DisplayIcon" "$INSTDIR\VideoCutList.exe"
  WriteRegStr HKCU "${APP_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd

Section "Uninstall"
  !insertmacro CheckInstallation
  ClearErrors
  Delete "$INSTDIR\VideoCutList.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\tools\source\build-media-tools.sh"
  Delete "$INSTDIR\tools\source\ffmpeg.tar.xz"
  Delete "$INSTDIR\tools\source\x264.tar.xz"
  Delete "$INSTDIR\tools\ffmpeg.exe"
  Delete "$INSTDIR\tools\ffprobe.exe"
  Delete "$INSTDIR\tools\NOTICE.txt"
  Delete "$INSTDIR\tools\FFmpeg-COPYING.txt"
  Delete "$INSTDIR\tools\FFmpeg-LICENSE.md"
  Delete "$INSTDIR\tools\x264-COPYING.txt"
  IfErrors blocked
  Delete "$SMPROGRAMS\VideoCutList.lnk"
  DeleteRegKey HKCU "${APP_KEY}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR\tools\source"
  RMDir "$INSTDIR\tools"
  RMDir "$INSTDIR"
SectionEnd
