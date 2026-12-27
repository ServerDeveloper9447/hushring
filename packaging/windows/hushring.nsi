!include "MUI2.nsh"
!include "Sections.nsh"
!include "WinMessages.nsh"

Unicode True
RequestExecutionLevel user

!ifndef VERSION
  !define VERSION "1.0.0"
!endif
!ifndef ARCH
  !define ARCH "amd64"
!endif

!define APP_NAME "HushRing"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"
!define PROTO_KEY "Software\Classes\hush"

Name "${APP_NAME} ${VERSION}"
OutFile "../../dist/HushRing-Setup-windows-${ARCH}.exe"
InstallDir "$LOCALAPPDATA\HushRing"
InstallDirRegKey HKCU "Software\${APP_NAME}" "InstallDir"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE CheckBeforeInstall
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

; Add or remove $INSTDIR in the user PATH. path.ps1 must sit next to this .nsi
!macro EditPath ACTION
  InitPluginsDir
  File "/oname=$PLUGINSDIR\path.ps1" "path.ps1"
  StrCpy $1 "$INSTDIR"
  StrCpy $2 $1 1 -1
  StrCmp $2 "\" 0 +2
    StrCpy $1 $1 -1
  nsExec::Exec '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$PLUGINSDIR\path.ps1" ${ACTION} "$1"'
  Pop $0
  StrCmp $0 "0" 0 +3
    SendMessage ${HWND_BROADCAST} ${WM_WININICHANGE} 0 "STR:Environment" /TIMEOUT=5000
    Goto +2
  MessageBox MB_OK|MB_ICONEXCLAMATION "Could not update your PATH. Please ${ACTION} this folder manually:$\r$\n$INSTDIR" /SD IDOK
!macroend

; Fail early with a friendly message if an installed binary is currently running.
!macro CheckNotRunning EXE_PATH LABEL
  IfFileExists "${EXE_PATH}" 0 +7
    ClearErrors
    FileOpen $0 "${EXE_PATH}" a
    IfErrors 0 +3
      MessageBox MB_OK|MB_ICONSTOP "Please close all running ${LABEL} windows and try again." /SD IDOK
      Abort
    FileClose $0
!macroend

Section "${APP_NAME} CLI (required)" SecCLI
  SectionIn RO
  SetOutPath "$INSTDIR"
  !insertmacro CheckNotRunning "$INSTDIR\hushring.exe" "HushRing CLI"
  File "../../dist/hushring.exe"
  File "../../LICENSE"
  File "../../THIRD_PARTY_NOTICES.txt"

  WriteRegStr HKCU "Software\${APP_NAME}" "InstallDir" "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Add/Remove Programs entry (user-scoped, no UAC)
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1

  !insertmacro EditPath add
SectionEnd

Section "${APP_NAME} GUI" SecGUI
  SetOutPath "$INSTDIR"
  !insertmacro CheckNotRunning "$INSTDIR\hushring-gui.exe" "HushRing"
  File "../../dist/hushring-gui.exe"

  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\hushring-gui.exe"

  ; Register hush:// protocol handler (HKCU, no UAC)
  WriteRegStr HKCU "${PROTO_KEY}" "" "URL:HushRing Protocol"
  WriteRegStr HKCU "${PROTO_KEY}" "URL Protocol" ""
  WriteRegStr HKCU "${PROTO_KEY}\shell\open\command" "" '"$INSTDIR\hushring-gui.exe" "%1"'
SectionEnd

LangString DESC_SecCLI ${LANG_ENGLISH} "Headless hushring CLI binary and user PATH entry."
LangString DESC_SecGUI ${LANG_ENGLISH} "Standalone desktop GUI, Start Menu shortcut, and hush:// protocol handler."

Function CheckBeforeInstall
  !insertmacro CheckNotRunning "$INSTDIR\hushring.exe" "HushRing CLI"
  SectionGetFlags ${SecGUI} $0
  IntOp $0 $0 & ${SF_SELECTED}
  StrCmp $0 "0" skip_gui_check
    !insertmacro CheckNotRunning "$INSTDIR\hushring-gui.exe" "HushRing"
  skip_gui_check:
FunctionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecCLI} $(DESC_SecCLI)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecGUI} $(DESC_SecGUI)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  !insertmacro CheckNotRunning "$INSTDIR\hushring.exe" "HushRing CLI"
  !insertmacro CheckNotRunning "$INSTDIR\hushring-gui.exe" "HushRing"
  !insertmacro EditPath remove

  ; Only remove hush:// if it still points at this install
  ReadRegStr $1 HKCU "${PROTO_KEY}\shell\open\command" ""
  StrCmp $1 '"$INSTDIR\hushring-gui.exe" "%1"' 0 +2
    DeleteRegKey HKCU "${PROTO_KEY}"

  Delete "$INSTDIR\hushring.exe"
  Delete "$INSTDIR\hushring-gui.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "Software\${APP_NAME}"
SectionEnd
