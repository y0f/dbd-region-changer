# Guide

[Install](#install) | [Use](#use) | [Problems](#problems) | [Uninstall](#uninstall)

## Install

### Windows

1. [Download the installer](https://github.com/y0f/dbd-region-changer/releases/latest/download/dbdregion-setup-windows-amd64.exe) and run it.
2. If Windows says it protected your PC, click **More info**, then **Run anyway**. The app is not
   code-signed.
3. Open **DBD Region Changer** from the Start menu, and accept the administrator prompt. Firewall
   rules need it.

There is also a [version without installer](https://github.com/y0f/dbd-region-changer/releases/latest/download/dbdregion-windows-amd64.exe).

### Linux

```bash
curl -LO https://github.com/y0f/dbd-region-changer/releases/latest/download/dbdregion-linux-amd64
chmod +x dbdregion-linux-amd64
./dbdregion-linux-amd64
```

It needs x86-64, glibc 2.34 or newer, X11 or XWayland, OpenGL, iptables with ip6tables, and
pkexec with a polkit agent.

### Verify a download

Each release has a [`SHA256SUMS`](https://github.com/y0f/dbd-region-changer/releases/latest/download/SHA256SUMS) file.

## Use

| 1. Pick a region | 2. Lock it |
|:---:|:---:|
| <img src="img/preview.png" alt="The app with Frankfurt picked from the list of regions" width="340"> | <img src="img/locked.png" alt="The app locked to Frankfurt" width="340"> |
| Close the game first. More bars are better. | Click **Lock region**, then start the game. |

To switch, pick another region and lock again. To go back to normal, click **Unlock**.

A lock stays after you close the app. On Linux it also ends when you restart the computer.

Beacons change address now and then. On Windows the app follows them while it is open. On Linux
that would ask for your password each time, so lock again if a lock stops working.

## Problems

| You see | Do this |
|---|---|
| The lock does nothing | Restart the game. It measures regions when it starts. |
| *Dead by Daylight was not found* | Choose **Set DBD path** in the **...** menu, and pick `DeadByDaylight-...-Shipping.exe`. |
| *Windows Firewall is turned off* | Turn it on. The lock needs it. |
| *The Windows Firewall service is not running* | Another firewall may have replaced it. Turn that off. |
| *Could not look up every region's servers* | Check your connection, VPN and DNS filter, then try again. |
| *Estimate* next to a region | Its beacon did not answer, so this is the latency to another AWS server there. |
| *No response* next to a region | Neither answered. The other regions still work. |

Something else? [Open an issue](https://github.com/y0f/dbd-region-changer/issues) and attach the
log, from **Export log** in the **...** menu. If the app crashed, attach `dbdregion-crash-....log`
from `%TEMP%`, or from `/tmp` on Linux.

## Uninstall

**Windows:** uninstall it in Settings. That removes the lock too.

**Linux, or without installer:** click **Unlock**, then delete the file.
