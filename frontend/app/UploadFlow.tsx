"use client";

import { useState } from "react";
import type { JobType } from "@/lib/types";
import { submitJob } from "@/lib/api";
import ModeSelector from "@/components/ui/ModeSelector";
import DropZone from "@/components/ui/DropZone";
import JobStatus from "@/components/ui/JobStatus";

export default function UploadFlow() {
  const [mode, setMode] = useState<JobType>("detect");
  const [jobId, setJobId] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const handleModeChange = (m: JobType) => {
    setMode(m);
    setJobId(null);
    setSubmitError(null);
  };

  const handleSubmit = async (file: File) => {
    setLoading(true);
    setSubmitError(null);
    try {
      const res = await submitJob(file, mode);
      setJobId(res.job_id);
    } catch (e) {
      setSubmitError(e instanceof Error ? e.message : "Submission failed. Is the API running?");
    } finally {
      setLoading(false);
    }
  };

  const handleReset = () => {
    setJobId(null);
    setSubmitError(null);
  };

  return (
      <>
        {!jobId && (
            <>
              <ModeSelector mode={mode} onChange={handleModeChange} />
              <DropZone mode={mode} onSubmit={handleSubmit} loading={loading} />
              {submitError && (
                  <p
                      style={{
                        maxWidth: 680,
                        margin: "0.75rem auto",
                        padding: "0 1.5rem",
                        fontSize: "0.82rem",
                        color: "var(--c-warn)",
                        textAlign: "center",
                      }}
                  >
                    {submitError}
                  </p>
              )}
            </>
        )}

        {jobId && (
            <>
              <JobStatus jobId={jobId} mode={mode} onReset={handleReset} />
              <div
                  style={{
                    maxWidth: 680,
                    margin: "0 auto",
                    padding: "0 1.5rem",
                    textAlign: "center",
                  }}
              >
                <button
                    onClick={handleReset}
                    style={{
                      background: "none",
                      border: "none",
                      color: "var(--c-text-muted)",
                      fontSize: "0.82rem",
                      cursor: "pointer",
                      letterSpacing: "0.08em",
                      fontFamily: "var(--font-mono)",
                      marginTop: "0.5rem",
                      textDecoration: "underline",
                      textUnderlineOffset: "3px",
                    }}
                >
                  Analyze another image
                </button>
              </div>
            </>
        )}
      </>
  );
}