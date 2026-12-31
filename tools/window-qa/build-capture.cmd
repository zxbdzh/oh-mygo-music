@echo off
rem usage: build-capture.cmd <absolute output directory>
rem Builds capture.exe and its .obj into the output directory.
rem The VS C++ toolchain is located with vswhere; no install is performed.
setlocal
if not "%~2"=="" goto usage
if "%~1"=="" goto usage
set "OUT=%~f1"
if not "%OUT:~1,1%"==":" goto usage
if not exist "%OUT%" mkdir "%OUT%"
if not exist "%OUT%" (
  echo build-capture: cannot create output directory "%OUT%"
  exit /b 1
)

set "VSWHERE=%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe"
if not exist "%VSWHERE%" (
  echo build-capture: vswhere.exe not found
  exit /b 1
)
set "VSPATH="
for /f "usebackq delims=" %%i in (`"%VSWHERE%" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VSPATH=%%i"
if not defined VSPATH (
  echo build-capture: no VS installation with C++ tools found
  exit /b 1
)
call "%VSPATH%\VC\Auxiliary\Build\vcvars64.bat" >nul
if errorlevel 1 (
  echo build-capture: vcvars64.bat failed
  exit /b 1
)

cl /nologo /std:c++17 /utf-8 /EHsc /O2 /W3 /Fe:"%OUT%\capture.exe" /Fo:"%OUT%\\" "%~dp0capture.cpp" /link d3d11.lib dxgi.lib windowscodecs.lib windowsapp.lib ole32.lib user32.lib
if errorlevel 1 (
  echo build-capture: compile failed
  exit /b 1
)
echo build-capture: ok "%OUT%\capture.exe"
exit /b 0

:usage
echo usage: build-capture.cmd ^<absolute output directory^>
exit /b 2
