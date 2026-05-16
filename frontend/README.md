# Lens — AI Media Intelligence Frontend

Next.js 14 · Tailwind CSS · CSS Modules · TypeScript

## Setup

```bash
# 1. Install dependencies
npm install

# 2. Configure your API URL
cp .env.local.example .env.local
# Edit NEXT_PUBLIC_API_URL to point at your running ai-media-api

# 3. Start the dev server
npm run dev
```

Open [http://localhost:3000](http://localhost:3000).

## Environment variables

| Variable | Default | Description |
|---|---|---|
| `NEXT_PUBLIC_API_URL` | `http://localhost:8080` | Base URL of the ai-media-api backend |

## Project structure

```
app/
  layout.tsx        — Root layout with fonts + effects
  page.tsx          — Home page (server component)
  UploadFlow.tsx    — Client-side upload + job state

components/
  layout/
    Header.tsx / .module.css
    Hero.tsx / .module.css
    Features.tsx / .module.css
    Footer.tsx / .module.css
  ui/
    ModeSelector.tsx / .module.css   — Detect / Clean tab toggle
    DropZone.tsx / .module.css       — Drag-and-drop file uploader
    JobStatus.tsx / .module.css      — Polling, queue position, results

lib/
  api.ts     — API client (submit, poll, download)
  types.ts   — TypeScript interfaces for API responses

styles/
  globals.css          — CSS variables, resets, scrollbar
  layout.module.css    — Body, scanline, grain overlay
  page.module.css      — Page wrapper, background grid
```

## Features

- **Detect mode** — Submit an image, get back AI-detection verdict with confidence level, generator attribution, and per-signal breakdown
- **Clean mode** — Strip all metadata; see exactly what was removed and download the cleaned file
- **Queue position + ETA** — Shown while job is pending/processing
- **5-second polling** — Auto-updates until `done` or `failed`
- **Mobile-friendly** — Responsive at all breakpoints
