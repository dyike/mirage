[Setup]
AppId=com.dyike.mirage
AppName=Mirage
AppVersion={#Version}
VersionInfoVersion={#Version}
DefaultDirName={localappdata}\Programs\Mirage
PrivilegesRequired=lowest
ArchitecturesAllowed={#Platform}
DisableProgramGroupPage=yes
UninstallDisplayIcon={app}\mirage.exe
SetupIconFile={#Stage}\mirage.ico
OutputDir=..\dist
OutputBaseFilename=Mirage-{#Version}-windows-{#Arch}-setup
Compression=lzma2
SolidCompression=yes
#ifdef Signing
SignTool=mirage
SignedUninstaller=yes
#endif

[Files]
#ifdef Signing
Source: "{#Stage}\mirage.exe"; DestDir: "{app}"; Flags: ignoreversion signcheck
#else
Source: "{#Stage}\mirage.exe"; DestDir: "{app}"; Flags: ignoreversion
#endif
Source: "..\internal\audio\internal\eldcodec\NOTICE"; DestDir: "{app}"; DestName: "FDK-AAC-NOTICE.txt"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\Mirage"; Filename: "{app}\mirage.exe"
