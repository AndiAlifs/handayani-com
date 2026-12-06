# Code review — whole codebase, forty-eighth pass (2026-12-07)

**Scope:** the whole repository at `c5c86ac`. This pass covered the instructor's QR scanner, `frontend/src/app/dashboard/sesi-murid/qr-scanner.ts`, which no earlier pass had reviewed, and how the Sesi Murid screen starts and stops it.

There was no branch diff, so every finding is **pre-existing**.
**Effort:** high (recall-oriented).

## Summary

| # | Severity | Area | Finding | Status |
|---|----------|------|---------|--------|
| 1 | pre-existing | QR scanner | Stopping the scanner while the camera is still starting leaves the camera on after the screen has moved on | ✅ Fixed |

Verification:
- Frontend: `ng test` (headless Chrome) passes 1252 tests.
- Run against the old `qr-scanner.ts`, both new specs fail:
  - the late stream's track was never stopped, and the scan loop started;
  - an overtaken start took over the video from the newer one.

---

## 1. The camera outlives the scanner

- **File:** [qr-scanner.ts](../frontend/src/app/dashboard/sesi-murid/qr-scanner.ts) (`start`, `stop`)
- **Problem:**
  - `start()` awaits `getUserMedia`, which waits on the browser's camera prompt for as long as the instructor takes to answer, and on a slow camera after that.
  - `stop()` releases `this.stream`, and during that wait there is none yet.
  - When the camera arrived afterwards, `start()` attached it, played it and began polling. The `stopped` flag ended the scan loop, but nothing stopped the camera's track.
- **Failure scenarios:**
  1. **The instructor leaves:** they open the scanner, then press Batal (cancel) or go to another screen while the prompt is up. After they answer, the camera turns on and stays on, light lit and battery draining, on a screen that is no longer scanning. It goes off only after another scan and stop, or a reload.
  2. **The instructor scans again:** they cancel and immediately scan again. The first, late `start()` replaced the second one's video stream and orphaned it.
- **Fix:**
  - Every `start()` and `stop()` bumps a generation counter.
  - After each await (the camera, playback, loading jsQR), a `start()` that has been overtaken stops the stream it just received and returns, without touching the video or the newer session.
- **Specs:**
  - `stop() while the camera is still starting releases it when it arrives`
  - `a start overtaken by stop() and a new start leaves the new camera alone`

---

## Reviewed with no finding

- **Error mapping:** camera failures map to four distinct messages:
  - refused;
  - no camera;
  - not a secure context, where `mediaDevices` is missing outside HTTPS;
  - unknown.

  The manual code entry always stays available.
- **Scan loops:**
  - **The native `BarcodeDetector` loop** treats a failed decode between frames as normal and stops at the first code.
  - **The jsQR fallback** is loaded only where the native detector is missing, waits for `HAVE_ENOUGH_DATA` and stops at the first code.
- **The Sesi Murid screen** stops the scanner on a code, on a failure, on cancel and on destroy. An overtaken `start()` now returns quietly, and the screen's state was already set by whatever overtook it.
