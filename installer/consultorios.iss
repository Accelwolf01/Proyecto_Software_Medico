; Instalador Inno Setup para Sistema de Consultorios Médicos
; Compilar con: iscc consultorios.iss
; Requiere Inno Setup 6.2+ (Unicode)

#define MyAppName "Sistema de Consultorios"
#define MyAppVersion "1.0.0.0"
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
LicenseFile=..\LICENSE
InfoBeforeFile=info_before.txt
OutputDir=..\dist
OutputBaseFilename=consultorios_setup_{#MyAppVersion}
; SetupIconFile queda desactivado a propósito: no existe ningún .ico en el
; repositorio y el script apuntaba a installer\icon.ico, así que ISCC fallaba
; antes de empezar. Se activa cuando exista el icono definitivo (T9.9).
; SetupIconFile=installer\icon.ico
Compression=lzma/ultra
SolidCompression=yes
WizardStyle=modern
ArchitecturesInstallIn64BitMode=x64compatible
ArchitecturesAllowed=x64compatible
PrivilegesRequired=admin
RestartIfNeededByRun=yes

[Languages]
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "startserver"; Description: "Iniciar el servidor automáticamente al encender Windows (como servicio)"; GroupDescription: "Opciones de servidor"; Flags: checkedonce
Name: "firewall"; Description: "Configurar regla de Firewall de Windows para el puerto 8080 (red local)"; GroupDescription: "Opciones de servidor"; Flags: checkedonce

[Files]
Source: "..\consultorios.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "start_server.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "choose_port.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "service_install.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "service_uninstall.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "firewall_add.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "firewall_remove.ps1"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\start_server.bat"; WorkingDir: "{app}"; IconFilename: "{app}\{#MyAppExeName}"; Comment: "Iniciar el servidor y abrir el asistente"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{commondesktop}\{#MyAppName}"; Filename: "{app}\start_server.bat"; WorkingDir: "{app}"; IconFilename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Run]
; Crear estructura de directorios de datos. Vive en ProgramData porque el
; servicio corre como SYSTEM y su perfil no es el del usuario que instala.
Filename: "{cmd}"; Parameters: "/c mkdir ""{commonappdata}\Consultorios\data"" ""{commonappdata}\Consultorios\data\attachments"" ""{commonappdata}\Consultorios\data\documents"" ""{commonappdata}\Consultorios\backups"""; StatusMsg: "Creando directorios de datos..."; Flags: runhidden waituntilterminated

; El equipo lo usan varias cuentas del consultorio y cualquiera de ellas tiene
; que poder abrir el servidor si el servicio está detenido. El control de acceso
; a la historia clínica vive en la aplicación (usuarios, roles, auditoría), no
; en el permiso de carpeta, que solo impide que un usuario sin privilegios
; escriba donde ni siquiera podría arrancar.
Filename: "{cmd}"; Parameters: "/c icacls ""{commonappdata}\Consultorios"" /grant *S-1-5-32-545:(OI)(CI)M /T /C >nul 2>&1"; StatusMsg: "Habilitando el acceso a los datos del consultorio..."; Flags: runhidden waituntilterminated

; Elegir un puerto libre antes de tocar el firewall o el servicio
Filename: "powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\choose_port.ps1"""; StatusMsg: "Eligiendo el puerto del servidor..."; Flags: runhidden waituntilterminated

; Configurar servicio de Windows (si se seleccionó)
Filename: "{app}\service_install.bat"; Parameters: "{app}"; StatusMsg: "Instalando servicio de Windows..."; Flags: runhidden waituntilterminated; Tasks: startserver

; Configurar firewall (si se seleccionó)
Filename: "powershell.exe"; Parameters: "-ExecutionPolicy Bypass -File ""{app}\firewall_add.ps1"""; StatusMsg: "Configurando firewall de Windows..."; Flags: runhidden waituntilterminated; Tasks: firewall

; Arrancar el servidor y abrir el asistente en el navegador
Filename: "{app}\start_server.bat"; Description: "Iniciar el servidor y abrir el asistente de configuración"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
Type: files; Name: "{app}\server_port.txt"

[UninstallRun]
; Cerrar cualquier servidor abierto por el acceso directo antes de borrar archivos
Filename: "{cmd}"; Parameters: "/c taskkill /IM {#MyAppExeName} /F"; RunOnceId: "CerrarServidor"; Flags: runhidden waituntilterminated

; Detener y desinstalar servicio
Filename: "{app}\service_uninstall.bat"; Parameters: "{app}"; RunOnceId: "ServicioServidor"; StatusMsg: "Desinstalando servicio de Windows..."; Flags: runhidden waituntilterminated

; Quitar regla de firewall
Filename: "powershell.exe"; Parameters: "-ExecutionPolicy Bypass -File ""{app}\firewall_remove.ps1"""; RunOnceId: "ReglaFirewall"; StatusMsg: "Quitando regla de firewall..."; Flags: runhidden waituntilterminated

[Code]
// Verificar si ya existe una instalación previa y, si los datos quedaron en la
// ubicación de la versión anterior (perfil del usuario), copiarlos a la nueva.
function InitializeSetup(): Boolean;
var
  LegacyDir: String;
  NewDir: String;
  ResultCode: Integer;
begin
  LegacyDir := ExpandConstant('{localappdata}\Consultorios\data');
  NewDir := ExpandConstant('{commonappdata}\Consultorios\data');

  if DirExists(NewDir) then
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
      if not DelTree(NewDir, True, True, True) then
      begin
        MsgBox('No se pudo eliminar la carpeta de datos anterior. Ciérrela si está abierta e intente de nuevo.', mbError, MB_OK);
        Result := False;
        exit;
      end;
    end;
  end
  else if DirExists(LegacyDir) then
  begin
    // La versión 1.0.0 guardaba los datos en el perfil del usuario que instalaba.
    // Se copian (no se mueven) para que el servicio, que corre como SYSTEM, los
    // encuentre; el original queda como respaldo.
    if MsgBox('Se encontraron datos de una instalación anterior en:' + #13#10 + LegacyDir + #13#10 + #13#10 +
              'El servicio del servidor usa ahora la carpeta de la máquina:' + #13#10 + NewDir + #13#10 + #13#10 +
              '¿Desea copiar los datos a la nueva ubicación? El original se conserva.',
              mbInformation, MB_YESNO) = IDYES then
    begin
      if not Exec(ExpandConstant('{cmd}'),
        '/c robocopy "' + LegacyDir + '" "' + NewDir + '" /E >nul 2>&1',
        '', SW_HIDE, ewWaitUntilTerminated, ResultCode) then
      begin
        MsgBox('No se pudo copiar la carpeta de datos. Copie su contenido a mano antes de continuar.', mbError, MB_OK);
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