!include "WinMessages.nsh"

LangString HuncrowPathUpdateError ${LANG_ENGLISH} "Could not update the current user's PATH in HKCU\Environment."
LangString HuncrowPathUpdateError ${LANG_SIMPCHINESE} "无法更新 HKCU\Environment 中当前用户的 PATH。"
LangString HuncrowPathUpdateError ${LANG_TRADCHINESE} "無法更新 HKCU\Environment 中目前使用者的 PATH。"
LangString HuncrowPathBroadcastError ${LANG_ENGLISH} "Could not notify other applications of the PATH change."
LangString HuncrowPathBroadcastError ${LANG_SIMPCHINESE} "无法通知其他应用 PATH 已更改。"
LangString HuncrowPathBroadcastError ${LANG_TRADCHINESE} "無法通知其他應用程式 PATH 已變更。"

Var HuncrowPathOriginal
Var HuncrowPathResult
Var HuncrowPathJoin
Var HuncrowPathDir
Var HuncrowPathTail
Var HuncrowPathItem
Var HuncrowPathMore
Var HuncrowPathComparable
Var HuncrowPathOffset
Var HuncrowPathChar
Var HuncrowPathQuoted
Var HuncrowPathLength

; Take one raw entry from the remaining PATH, splitting on semicolons outside
; quotes. Keep the delimiter in HuncrowPathMore so empty entries survive.
!macro HuncrowPathTakeItem label
  StrCpy $HuncrowPathOffset 0
  StrCpy $HuncrowPathQuoted 0
  huncrow_${label}_scan:
    StrCpy $HuncrowPathChar $HuncrowPathTail 1 $HuncrowPathOffset
    StrCmpS $HuncrowPathChar "" huncrow_${label}_split
    StrCmpS $HuncrowPathChar '$\"' 0 huncrow_${label}_separator
    IntOp $HuncrowPathQuoted $HuncrowPathQuoted ^ 1
  huncrow_${label}_separator:
    StrCmp $HuncrowPathQuoted 1 huncrow_${label}_advance
    StrCmpS $HuncrowPathChar ";" huncrow_${label}_split
  huncrow_${label}_advance:
    IntOp $HuncrowPathOffset $HuncrowPathOffset + 1
    Goto huncrow_${label}_scan
  huncrow_${label}_split:
    StrCpy $HuncrowPathMore $HuncrowPathChar
    StrCpy $HuncrowPathItem $HuncrowPathTail $HuncrowPathOffset
    IntOp $HuncrowPathOffset $HuncrowPathOffset + 1
    StrCpy $HuncrowPathTail $HuncrowPathTail "" $HuncrowPathOffset
!macroend

; Normalize only the copy used for comparison. The original entry is retained.
!macro HuncrowPathNormalize value label
  StrCpy $HuncrowPathChar ${value} 1
  StrCmpS $HuncrowPathChar '$\"' 0 huncrow_${label}_strip
  StrCpy $HuncrowPathChar ${value} 1 -1
  StrCmpS $HuncrowPathChar '$\"' 0 huncrow_${label}_strip
  StrCpy ${value} ${value} -1 1
  huncrow_${label}_strip:
    StrCpy $HuncrowPathChar ${value} 1 -1
    StrCmpS $HuncrowPathChar "\" huncrow_${label}_trim
    StrCmpS $HuncrowPathChar "/" 0 huncrow_${label}_normalized
  huncrow_${label}_trim:
    StrCpy ${value} ${value} -1
    Goto huncrow_${label}_strip
  huncrow_${label}_normalized:
!macroend

!macro HuncrowEditUserPath operation
  ClearErrors
  ReadRegStr $HuncrowPathOriginal HKCU "Environment" "Path"
  IfErrors 0 huncrow_path_read

  ; ReadRegStr also fails on an existing value with an unsupported size/type.
  ; Look for the value name before treating the user's PATH as empty.
  StrCpy $HuncrowPathOffset 0
  huncrow_path_find_value:
    ClearErrors
    EnumRegValue $HuncrowPathChar HKCU "Environment" $HuncrowPathOffset
    IfErrors huncrow_path_missing
    StrCmp $HuncrowPathChar "Path" huncrow_path_failed
    IntOp $HuncrowPathOffset $HuncrowPathOffset + 1
    Goto huncrow_path_find_value
  huncrow_path_missing:
    StrCpy $HuncrowPathOriginal ""

  huncrow_path_read:
    StrCpy $HuncrowPathDir $INSTDIR
    !insertmacro HuncrowPathNormalize $HuncrowPathDir directory
    StrCpy $HuncrowPathTail $HuncrowPathOriginal
    StrCpy $HuncrowPathResult ""
    StrCpy $HuncrowPathJoin ""
  huncrow_path_next_item:
    !insertmacro HuncrowPathTakeItem item
    StrCmp $HuncrowPathQuoted 1 huncrow_path_failed
    StrCpy $HuncrowPathComparable $HuncrowPathItem
    !insertmacro HuncrowPathNormalize $HuncrowPathComparable entry
    !if "${operation}" == "install"
      StrCmp $HuncrowPathComparable $HuncrowPathDir huncrow_path_notify
    !else
      StrCmp $HuncrowPathComparable $HuncrowPathDir huncrow_path_next
      StrCpy $HuncrowPathResult "$HuncrowPathResult$HuncrowPathJoin$HuncrowPathItem"
      StrCpy $HuncrowPathJoin ";"
    huncrow_path_next:
    !endif
    StrCmpS $HuncrowPathMore ";" huncrow_path_next_item

    !if "${operation}" == "install"
      ; Add quotes for a custom install directory containing a semicolon.
      StrCpy $HuncrowPathTail $INSTDIR
      !insertmacro HuncrowPathTakeItem destination
      StrCpy $HuncrowPathQuoted ""
      StrLen $HuncrowPathLength $INSTDIR
      StrCmpS $HuncrowPathMore ";" 0 huncrow_path_measure
      StrCpy $HuncrowPathQuoted '$\"'
      IntOp $HuncrowPathLength $HuncrowPathLength + 2
    huncrow_path_measure:
      StrLen $HuncrowPathOffset $HuncrowPathOriginal
      StrCmpS $HuncrowPathOriginal "" huncrow_path_check_size
      StrCpy $HuncrowPathJoin ";"
      IntOp $HuncrowPathLength $HuncrowPathLength + 1
    huncrow_path_check_size:
      IntOp $HuncrowPathLength $HuncrowPathLength + $HuncrowPathOffset
      ; The compiler's string limit includes the terminating NUL.
      IntCmp $HuncrowPathLength ${NSIS_MAX_STRLEN} huncrow_path_failed 0 huncrow_path_failed
      StrCpy $HuncrowPathResult "$HuncrowPathOriginal$HuncrowPathJoin$HuncrowPathQuoted$INSTDIR$HuncrowPathQuoted"
    !else
      StrCmpS $HuncrowPathOriginal $HuncrowPathResult huncrow_path_notify
    !endif

    ClearErrors
    WriteRegExpandStr HKCU "Environment" "Path" $HuncrowPathResult
    IfErrors huncrow_path_failed
  huncrow_path_notify:
    ClearErrors
    SendMessage ${HWND_BROADCAST} ${WM_SETTINGCHANGE} 0 "STR:Environment" /TIMEOUT=1000
    IfErrors 0 huncrow_path_done
    DetailPrint "$(HuncrowPathBroadcastError)"
    Goto huncrow_path_done
  huncrow_path_failed:
    DetailPrint "$(HuncrowPathUpdateError)"
    ; The app itself is installed: the command is extra, and an update must
    ; not fail over it.
    MessageBox MB_OK|MB_ICONEXCLAMATION "$(HuncrowPathUpdateError)" /SD IDOK
  huncrow_path_done:
!macroend

!macro customInstall
  !insertmacro HuncrowEditUserPath install
!macroend

!macro customUnInstall
  !insertmacro HuncrowEditUserPath uninstall
!macroend
