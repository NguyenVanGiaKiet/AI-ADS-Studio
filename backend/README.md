# Backend: local Vietnamese TTS

Speech generation runs locally with Piper and bundled Vietnamese models: VAI 1000, 25Hours, and Piper v3 with five speakers (Ngọc Lan, Minh Anh, Quang Huy, Thu Hà, and Yến Nhi). The Piper v3 model and config are from [CakeByVPBank on Hugging Face](https://huggingface.co/CakeByVPBank/piper-pgl-v4-vi_VN-version39_epoch39) and are listed as MIT licensed by the model publisher. It does not call an external TTS service or require paid TTS credits. Groq is still used to generate the Vietnamese advertisement script, so configure `GROQ_API_KEY` in `backend/.env` for script generation. VAI 1000 is the default voice.

You can add a named custom voice using a 3–30 second WAV, MP3, M4A, AAC, OGG, or FLAC file, or record a 3–8 second sample in the browser. Uploaded files are normalized to mono WAV before use. VieNeu-TTS generates the cloned speech locally on CPU; custom voice samples and their display names are stored in the signed-in account's private data directory and can be removed from the voice selector. The Vietnamese model is downloaded to the local Hugging Face cache on first use, so that first generation needs internet access. Only upload a voice you own or have permission to use.

Video remix modes are `standard` (normal cuts), `exclude_faces` (OpenCV samples the video and removes face-positive moments, including a short margin around each detection), and `product_zoom` (zooms into the lower-center area to reduce visible faces; this heuristic does not identify the product itself). Face detection runs locally with OpenCV's frontal-face Haar cascade and may miss profiles, occluded faces, or people whose faces are not visible. Install its runtime with the other Python dependencies below.

Optional karaoke subtitles are burned into the remixed video when `followSubtitles` is enabled. `subtitlePosition` accepts `bottom` (above the shopping-cart area) or `top` (below the search area); `subtitleStyle` accepts `white_yellow` (white upcoming words, yellow active word) or `white_gray` (gray upcoming words, white active word). Word timestamps are estimated from the generated script and target duration.

An optional MP3, WAV, M4A, AAC, OGG, or FLAC file can be uploaded to `POST /api/upload/background-music` as multipart field `file` (maximum file size 100 MB). Pass the returned ID as `backgroundMusicId` when creating a remix task. The audio loops to the video duration and is mixed quietly with the narration or source audio.

To reduce repeated remixes, the backend generates up to five variants by shuffling clip order and choosing different safe trim points. Each candidate is checked against prior output videos using SHA-256 plus sampled, time-aligned frame hashes. If candidates remain above the 60% visual-match threshold, it keeps the least-similar one and adds a warning to the task status. Absolute perceptual uniqueness cannot be guaranteed when the same source footage is reused; use additional source footage for stronger variety.

For each remix with voice replacement, the backend first measures the selected local Piper voice's natural syllables-per-second rate and caches that calibration for the process lifetime. Groq uses the measured rate, target video duration, and selected 0.7x-1.3x speed to write a script sized to fill the video naturally. FFmpeg then applies a final pitch-preserving `atempo` correction and pads/trims to the exact video duration; subtitles are timed over the same narration duration.

When a remix task requests multiple output videos with voice replacement enabled, Groq writes a separate script for each video using a different creative approach and the scripts already generated as context. Piper generates a separate narration for each script, and that same script is used for its video's subtitles. Exact duplicate scripts are retried up to three times; if Groq still repeats one, the task stops rather than silently producing repeated narration.

Script styles: `professional` is a clear, trustworthy ad read; `adam_drama` uses playful everyday drama and light dialogue; `adam_viral` uses fast viral pacing and occasional strong exclamations; `dan_da` uses plain, warm, rustic Vietnamese phrasing. All styles remain constrained to facts supplied in the product description.

Install Piper and the Python dependency used for local face detection:

```powershell
python -m pip install -r requirements.txt
```

Run the Go backend from this directory so its existing relative storage paths resolve as expected:

```powershell
Set-Location ..\frontend
npm run build
Set-Location ..\backend
go run .
```

With `go run .`, the backend serves the built frontend from `..\frontend\dist`; packaged builds serve the `web` directory beside the executable. Set `APP_WEB_DIR` to override the frontend directory.

Copy `backend/.env.example` to `backend/.env` before starting the server:

```dotenv
FRONTEND_ORIGINS=http://localhost:5173
```

The application supports email/password registration and sign-in. Passwords are bcrypt-hashed, and sessions use opaque, HttpOnly cookies backed by SQLite. All API and media routes require a valid session except health checks, registration/login, and the signed PayOS webhook. Video outputs, uploads, generated audio, and custom voices are stored separately under `DATA_DIR/users/<account-id>`. Task state is isolated per account in memory and, as before, is cleared when the backend restarts. Pre-account shared data is not imported.

Every newly registered account receives 5 free tokens once; existing accounts are not credited retroactively. Registration is limited to 5 attempts per IP address in a 15-minute window; excess requests receive HTTP 429 and a `Retry-After` header. This in-memory limit resets when the backend restarts and uses the direct peer address, so deployments behind a reverse proxy should also enforce rate limits at the proxy. Each successfully created video consumes one token, while unsuccessful outputs are not charged. Additional video packages (100/200/500 videos) and 30-day, per-video storage extensions can be purchased through PayOS. Checkout displays the PayOS-generated bank QR and transfer details in the app; the signed webhook confirms payment and credits tokens automatically, with server-side status polling as a fallback. Configure the receiving bank account in the PayOS merchant dashboard; the app never asks for a user's online-banking credentials. New videos are retained for 15 days by default and are permanently deleted after expiry. Configure `PAYOS_CLIENT_ID`, `PAYOS_API_KEY`, and `PAYOS_CHECKSUM_KEY` in `backend/.env`; set all three values or leave all blank to disable checkout. `PAYOS_RETURN_URL` and `PAYOS_CANCEL_URL` are optional and default to `http://127.0.0.1:8080/` for the desktop release. For a public web deployment, set them to the public HTTPS return page and register `POST https://<your-domain>/api/billing/payos/webhook` in the PayOS merchant configuration. Keep the backend behind HTTPS and never expose the PayOS credentials to the frontend.

For local development only, automatic token refill can be enabled for one test account by setting `APP_ENV=development`, `DEV_FREE_TOKEN_EMAIL`, and optionally `DEV_FREE_TOKENS` (defaults to 10) in `backend/.env`. When a completed task uses the account's remaining tokens, that amount is automatically added and the frontend refreshes the displayed balance. Do not configure these variables in production; the server refuses to enable the refill unless `APP_ENV=development`.

`DATA_DIR` defaults to `storage` and contains `accounts.sqlite` plus per-account media directories. When hosting the app, mount a persistent, writable volume at `DATA_DIR` (or configure `SQLITE_PATH` to a persistent SQLite file); ephemeral container filesystems will lose accounts and media on restart. SQLite deployments should use one backend instance and a local persistent disk, not a serverless or horizontally scaled filesystem. Put the backend behind HTTPS, configure `FRONTEND_ORIGINS` to the exact frontend origin(s), comma-separated, and set `LISTEN_ADDR` to the interface used by the hosting platform. The default listener remains `127.0.0.1` for local use. The frontend is served by the Go backend when built, so same-origin deployment is recommended for session cookies and protected media.

Email verification and password recovery are not configured; registration and login work directly with the supplied email and password.

The signed-in account page can update the display name, shop brand, and optional notification email with `PUT /api/auth/profile`. This email is stored as an account preference; outbound email notifications are not configured.

The backend uses `python` by default. Set `PIPER_PYTHON` if Piper is installed under another interpreter, or `PIPER_MODEL_PATH` to select another local Piper model. FFmpeg is required for remixing videos and for adjusting the generated speech rate.

Remix jobs run in a backend worker and continue while navigating between app sections. The frontend keeps the active task ID locally and resumes status polling after a page reload. Completed task outputs can be downloaded together as a ZIP from `GET /api/remix/tasks/{id}/download`. Download the entire output library from `GET /api/videos/download`, or send `POST /api/videos/download` with `{"videoIds":["..."]}` to download only selected videos as a ZIP.
