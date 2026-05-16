import type { Job, JobType, SubmitResponse } from "./types";

const API_BASE = process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";

export async function submitJob(
  file: File,
  type: JobType
): Promise<SubmitResponse> {
  const form = new FormData();
  form.append("file", file);
  form.append("type", type);

  const res = await fetch(`${API_BASE}/jobs`, {
    method: "POST",
    body: form,
  });

  if (!res.ok) {
    const text = await res.text().catch(() => "Unknown error");
    throw new Error(`Submit failed (${res.status}): ${text}`);
  }

  return res.json();
}

export async function pollJob(jobId: string): Promise<Job> {
  const res = await fetch(`${API_BASE}/jobs/${jobId}`, {
    cache: "no-store",
  });

  if (!res.ok) {
    if (res.status === 404) throw new Error("Job not found or expired.");
    throw new Error(`Poll failed (${res.status})`);
  }

  return res.json();
}

export function getDownloadUrl(jobId: string): string {
  return `${API_BASE}/jobs/${jobId}/download`;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function formatEta(seconds: number): string {
  if (seconds < 60) return `${seconds}s`;
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}m ${s}s`;
}
