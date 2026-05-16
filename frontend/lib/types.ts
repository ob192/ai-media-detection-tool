export type JobType = "detect" | "clean";
export type JobStatus = "pending" | "processing" | "done" | "failed";

export type Confidence = "none" | "possible" | "probable" | "definite";

export interface Signal {
  name: string;
  description?: string;
  weight?: number;
}

export interface DetectResult {
  file: string;
  is_ai: boolean;
  confidence: Confidence;
  generator: string;
  file_type: string;
  signals: Signal[];
}

export interface RemovedItem {
  kind: string;
  name: string;
  offset: number;
  size: number;
  reason: string;
}

export interface CleanResult {
  file_type: string;
  input_size: number;
  output_size: number;
  bytes_saved: number;
  removed: RemovedItem[];
}

export interface Job {
  job_id: string;
  type: JobType;
  status: JobStatus;
  position?: number;
  eta_seconds?: number;
  result?: DetectResult | CleanResult;
  download_url?: string;
  error?: string;
  created_at: string;
}

export interface SubmitResponse {
  job_id: string;
}
