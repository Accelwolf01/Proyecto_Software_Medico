; Instalador Inno Setup para Sistema de Consultorios Médicos
; Compilar con: iscc consultorios.iss
; Requiere Inno Setup 6.2+ (Unicode)

#define MyAppName "Sistema de Consultorios"
#define MyAppVersion "1.0.0"
#define MyAppPublisher "Accelwolf01"
#define MyAppURL "https://github.com/Accelwolf01/Proyecto_Software_Medico"
#define MyAppExeName "consultorios.exe"

[Setup]
AppId={{A1B2C3D4-E5F6-7890-ABCD-EF1234567890}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
AppSupportURL={#MyAppURL}
AppUpdatesURL={#MyAppURL}
DefaultDirName={autopf}\{#MyAppName}
DisableDirPage=yes
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
LicenseFile=LICENSE
InfoBeforeFile=installer\info_before.txt
OutputDir=..\dist
OutputBaseFilename=consultorios_setup_{#MyAppVersion}
; SetupIconFile queda desactivado a propósito: no existe ningún .ico en el
; repositorio y el script apuntaba a installer\icon.ico, así que ISCC fallaba
; antes de empezar. Se activa cuando exista el icono definitivo (T9.9).
; SetupIconFile=installer\icon.ico
Compression=lzma/ultra
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64
ArchitecturesAllowed=x64
PrivilegesRequired=admin
RestartIfNeededByRun=restart

[Languages]
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "quicklaunchicon"; Description: "{cm:CreateQuickLaunchIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked; OnlyBelowVersion: 0,6.1
Name: "startserver"; Description: "Iniciar el servidor automáticamente al encender Windows (como servicio)"; GroupDescription: "Opciones de servidor"; Flags: checkedonce
Name: "firewall"; Description: "Configurar regla de Firewall de Windows para el puerto 8080 (red local)"; GroupDescription: "Opciones de servidor"; Flags: checkedonce

[Files]
Source: "..\consultorios.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\web\*"; DestDir: "{app}\web"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "installer\service_install.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "installer\service_uninstall.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "installer\firewall_add.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "installer\firewall_remove.ps1"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; WorkingDir: "{app}"; Comment: "Iniciar servidor de consultorios"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{commondesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; WorkingDir: "{app}"; Tasks: desktopicon
Name: "{userappdata}\Microsoft\Internet Explorer\Quick Launch\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; WorkingDir: "{app}"; Tasks: quicklaunchicon

[Run]
; Crear estructura de directorios de datos
Filename: "{cmd}"; Parameters: "/c mkdir ""{localappdata}\Consultorios\data"" ""{localappdata}\Consultorios\data\attachments"" ""{localappdata}\Consultorios\data\documents"" ""{localappdata}\Consultorios\backups"""; StatusMsg: "Creando directorios de datos..."; Flags: runhidden waituntilterminated

; Configurar servicio de Windows (si se seleccionó)
Filename: "{app}\service_install.bat"; Parameters: "{app}"; StatusMsg: "Instalando servicio de Windows..."; Flags: runhidden waituntilterminated; Tasks: startserver

; Configurar firewall (si se seleccionó)
Filename: "powershell.exe"; Parameters: "-ExecutionPolicy Bypass -File ""{app}\firewall_add.ps1"""; StatusMsg: "Configurando firewall de Windows..."; Flags: runhidden waituntilterminated; Tasks: firewall

; Abrir navegador con asistente de primer arranque
Filename: "{app}\{#MyAppExeName}"; Parameters: "-data ""{localappdata}\Consultorios\data"" -addr 0.0.0.0:8080"; Description: "Iniciar servidor y abrir asistente de configuración"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Detener y desinstalar servicio
Filename: "{app}\service_uninstall.bat"; Parameters: "{app}"; StatusMsg: "Desinstalando servicio de Windows..."; Flags: runhidden waituntilterminated

; Quitar regla de firewall
Filename: "powershell.exe"; Parameters: "-ExecutionPolicy Bypass -File ""{app}\firewall_remove.ps1"""; StatusMsg: "Quitando regla de firewall..."; Flags: runhidden waituntilterminated

[Code]
// Verificar si ya existe una instalación previa
function InitializeSetup(): Boolean;
begin
  // Si ya existe el directorio de datos, avisar
  if DirExists(ExpandConstant('{localappdata}\Consultorios\data')) then
  begin
    if MsgBox('Se detectó una instalación previa con datos existentes.' + #13#10 +
              '¿Desea conservar los datos actuales (pacientes, historia clínica, respaldos)?' + #13#10 +
              'Seleccione "Sí" para conservar, "No" para borrar y empezar de cero.', mbInformation, MB_YESNO) = IDYES then
    begin
      // El usuario quiere conservar datos - no hacer nada especial
    end
    else
    begin
      // El usuario quiere borrar - eliminar directorio de datos
      if not DelTree(ExpandConstant('{localappdata}\Consultorios\data'), True, True, True) then
      begin
        MsgBox('No se pudo eliminar la carpeta de datos anterior. Ciérrela si está abierta e intente de nuevo.', mbError, MB_OK);
        Result := False;
        exit;
      end;
    end;
  end;
  Result := True;
end;

// Verificar permisos de administrador
function IsAdminLoggedOn(): Boolean;
begin
  Result := IsAdminInstallMode();
end;

// Página personalizada para mostrar progreso de configuración inicial
procedure CurPageChanged(CurPageID: Integer);
begin
  if CurPageID = wpFinished then
  begin
    // La página final ya muestra la opción de ejecutar el programa
  end;
end;

[CustomMessages]
spanish.InstallingService=Instalando servicio de Windows...
spanish.ConfiguringFirewall=Configurando firewall de Windows...
spanish.CreatingDataDirs=Creando directorios de datos...