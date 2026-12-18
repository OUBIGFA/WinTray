<div align="center">
  <img src="internal/branding/assets/logo.png" alt="WinTray logo" width="88">
  <h1>WinTray</h1>
  <p>Start apps in order at Windows sign-in and send their windows to the system tray.</p>
  <p>
    <img src="https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4" alt="Windows 10 and 11">
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-238636" alt="MIT License"></a>
  </p>
  <p><a href="https://github.com/OUBIGFA/WinTray/releases/latest"><strong>Download</strong></a> · <a href="README.md">简体中文</a> · English</p>
</div>

## Screenshots

<table>
  <tr>
    <td align="center" width="50%">
      <a href="image/01.en.png"><img src="image/01.en.png" alt="QQ with Close to tray and Close after login selected" width="100%"></a><br>
      <strong>Programs</strong>
    </td>
    <td align="center" width="50%">
      <a href="image/02.en.png"><img src="image/02.en.png" alt="Start at sign-in enabled with a three-second launch interval" width="100%"></a><br>
      <strong>Settings</strong>
    </td>
  </tr>
  <tr>
    <td align="center" width="50%">
      <a href="image/03.en.png"><img src="image/03.en.png" alt="Calculator and Remote Desktop Connection selected together" width="100%"></a><br>
      <strong>Installed apps</strong>
    </td>
    <td align="center" width="50%">
      <a href="image/04.en.png"><img src="image/04.en.png" alt="A backup script set to run in the background five minutes after sign-in, at most once a day" width="100%"></a><br>
      <strong>Custom timing</strong>
    </td>
  </tr>
</table>

## About WinTray

WinTray manages startup on Windows 10 and 11. It puts desktop programs, Store apps and scripts in one list. Choose when each starts, how its window appears and how long it runs.

## What you can do

- **Stagger launches** so your work apps open first and a backup script runs a few minutes later.
- **Keep the login window open** until you sign in to QQ or WeChat. WinTray then sends the main window to the tray.
- **Check a background task** by opening its console to read output or enter commands.
- **Group tray icons** in the WinTray menu on Windows 11. You can still open each app's own menu.

## Download and get started

| Download | How to open WinTray |
| --- | --- |
| [Installer · WinTray-Setup.exe](https://github.com/OUBIGFA/WinTray/releases/latest/download/WinTray-Setup.exe) | Run the installer. Open WinTray from the Start menu. |
| [Portable · WinTray-Portable.zip](https://github.com/OUBIGFA/WinTray/releases/latest/download/WinTray-Portable.zip) | Extract all files. Run `WinTray.exe`. |

Both editions share settings and logs in `%LOCALAPPDATA%\WinTray` for the same Windows account.

### Add your first app

Use the language icon in the upper right to switch between Chinese and English.

1. Under **Programs**, select **Installed apps**.
2. Search for **Notepad** and select its checkbox. Select **Add selected apps**. If an app is missing, use **Add Program** to select its `.exe` file.
3. Select **Notepad** in the list. Select **Launch Now** and check that the Notepad window opens.

To open Notepad each time you sign in, select **Launch at boot** under **Startup & schedule**. In **Settings**, make sure **Start at sign-in** is on. Check that Notepad opens the next time you sign in to Windows.

> WinTray enables **Start at sign-in** by default. Turning it off pauses WinTray schedules and restores the original startup entries.

## Optional features

### Choose a launch mode

Select an app under **Programs** and open **Startup & schedule**. Use **Launch Now** to try the selected mode.

| How it starts | What happens |
| --- | --- |
| **Start normally** (default) | The app controls its own startup. If you enable **Custom timing**, WinTray also schedules a launch. |
| **Close to tray** | WinTray closes the window after launch. Desktop apps can exit if they do not support closing to the tray. |
| **Run in background** | WinTray hides the console or Store app window. Other windows that the program opens can still appear. |
| **Launch at boot** | A scheduled task starts the desktop program or Store app at Windows sign-in. Existing tasks keep their permissions and delays. |

### Send QQ or WeChat to the tray after login

- For **QQ**, select `QQ.exe` and choose **Close to tray**. Enable **Close after login**. Sign in through QQ.
- For **WeChat**, select `Weixin.exe` or `WeChat.exe` and choose **Close to tray**. Enable **WeChat auto login**. WinTray clicks the login button. Scan the QR code or confirm on your phone when prompted.

Both login options are off by default. With either option on, WinTray waits until it recognizes the main window before closing it. For other programs, set **Wait before closing (sec)** to 0–600 seconds. The timer starts at launch and defaults to 0 seconds.

### Run a backup script five minutes after sign-in

1. Select **Add Program** and choose your backup script.
2. Select the script. Under **Startup & schedule**, select **Run in background**.
3. Turn on **Custom timing**. Set **Launch delay (min)** to `5`.
4. Set **Automatic exit (min)** to `0` so the script can finish on its own.
5. For one automatic launch per day, enable **Limit automatic launches**. Set both **Lookback period (days)** and **Maximum launches** to `1`.

After changing a number, press `Enter` or leave the field to save it.

> **Save your work before automatic exit.** When you first enable **Custom timing**, **Automatic exit** defaults to 30 minutes from launch. At the limit, WinTray ends the program and its child processes. This also applies to programs you start manually.

<details>
<summary>Time ranges and launch limits</summary>

- **Launch delay** starts at Windows sign-in. The range is 0–1440 minutes. The default is 0 minutes.
- **Automatic exit** accepts 0–1440 minutes. Set it to 0 to remove the time limit.
- **Limit automatic launches** is off by default. You can allow 1–1000 launches over the last 1–365 calendar days. This period includes today and uses local time. Restarting keeps the count.
- Manual launches and **Launch Now** do not count. When you enable the limit, WinTray takes over the desktop program's startup entries. The limit excludes scripts started by other tools and Store apps that start themselves.

</details>

### Group existing tray icons

On Windows 11, you can group icons for desktop programs and Store apps.

1. Under **Programs**, turn on **Tray** next to the app.
2. Right-click the WinTray icon in the system tray and find the app.
3. Click the app icon to open its window. Right-click the row to open the app's own tray menu.

Turn off **Tray** or exit WinTray to restore the original icon.

### Manage programs and windows

<details>
<summary>Add files, set arguments or change the launch order</summary>

- Drag files into **Programs** or select **Add Program**. If WinTray runs as administrator, use **Add Program**.
- Select a program. In **Program details**, edit its name, arguments or working directory. Leave the working directory blank to use the program folder. Windows sets the working directory for Store apps.
- To replace the program file, drag the new file onto the folder icon before the path. Click the icon to open the folder.
- Drag the icon on the left of a row or change its **Order** number. In **Settings → Timing**, adjust **Launch interval (seconds)**. The default is 3 seconds. The range is 0–120 seconds. This interval only affects programs that WinTray starts in sequence.
- To remove an entry, select the program and confirm **Delete**. WinTray keeps the program file.

</details>

<details>
<summary>Read console output or find a hidden window</summary>

- Select a running program and choose **Show Window** or **Hide Window**. Closing the console can end the program. Console output is lost when the program exits.
- For console programs in **Close to tray** mode, click the tray icon WinTray creates to show or hide the window.
- If a window opens slowly, increase **Window wait limit (seconds)** under **Settings → Timing**. The default is 10 seconds. The range is 0–120 seconds.
- After you select **Run silently**, open WinTray again to see the main window. To view logs, go to **Settings → Troubleshooting** and select **Open** next to **Logs**.

</details>

## Notes

### Run scripts

Scripts can use **Start normally** or **Run in background**. Check that the script runs on its own before adding it.

| Script | Requirement |
| --- | --- |
| `.bat`, `.cmd` | Windows Command Prompt |
| `.ps1` | Windows PowerShell |
| `.py`, `.pyw` | Windows can find `python.exe` or `pythonw.exe`, respectively |
| `.ahk` | Install AutoHotkey and check that double-clicking the script runs it |

### Existing startup entries

**Launch at boot** uses the desktop program's original startup arguments and permissions when available. Windows asks for confirmation when you first create a task that requires administrator privileges. If startup recovery fails, keep the data folder. Follow the error message and try again.

### Update or uninstall

- **Before updating**, select **Exit WinTray**. Run the new installer or extract the entire portable archive over the existing files.
- **To uninstall**, exit WinTray and run **Uninstall** from the WinTray folder in the Start menu.
- **To remove the portable edition**, turn off **Start at sign-in**. Exit WinTray and move its program folder to the Recycle Bin.

Uninstalling keeps your data. To erase it, go to **Settings → Troubleshooting** before uninstalling. Select **Reset…** next to **Reset data**. Confirming permanently deletes settings and logs.

## Source and license

OUBIGFA develops [WinTray](https://github.com/OUBIGFA/WinTray) under the [MIT License](LICENSE).

WinTray uses the Solar Linear icons by 480 Design, with colors adapted to the theme. [Icon credits and license (CC BY 4.0)](internal/ui/icons/LICENSE.solar)
