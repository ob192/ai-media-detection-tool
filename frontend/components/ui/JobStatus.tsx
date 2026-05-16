"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import type { CleanResult, DetectResult, Job, JobType } from "@/lib/types";
import { formatBytes, formatEta, getDownloadUrl, pollJob } from "@/lib/api";
import LinkedInNudge from "@/components/ui/LinkedInNudge";
import styles from "./JobStatus.module.css";

interface Props {
    jobId: string;
    mode: JobType;
    onReset: () => void;
}

export default function JobStatus({ jobId, mode, onReset }: Props) {
    const [job, setJob] = useState<Job | null>(null);
    const [error, setError] = useState<string | null>(null);
    const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null);

    const fetchJob = useCallback(async () => {
        try {
            const data = await pollJob(jobId);
            setJob(data);
            if (data.status === "done" || data.status === "failed") {
                if (intervalRef.current) clearInterval(intervalRef.current);
            }
        } catch (e) {
            setError(e instanceof Error ? e.message : "Polling failed");
            if (intervalRef.current) clearInterval(intervalRef.current);
        }
    }, [jobId]);

    useEffect(() => {
        fetchJob();
        intervalRef.current = setInterval(fetchJob, 5000);
        return () => {
            if (intervalRef.current) clearInterval(intervalRef.current);
        };
    }, [fetchJob]);

    const shortId = jobId.slice(0, 8).toUpperCase();

    return (
        <div className={styles.card}>
            <div className={styles.inner}>
                <div className={styles.topBar}>
          <span className={styles.jobId}>
            JOB <span>{shortId}…</span>
          </span>
                    {job && (
                        <span className={`${styles.statusPill} ${styles[job.status]}`}>
              <span className={styles.statusDot} />
                            {job.status}
            </span>
                    )}
                </div>

                {error && (
                    <div className={styles.failedBody}>
                        <div className={styles.failedIcon}>⚠</div>
                        <div className={styles.failedTitle}>Request failed</div>
                        <div className={styles.failedMsg}>{error}</div>
                        <button className={styles.retryBtn} onClick={onReset}>
                            Start over
                        </button>
                    </div>
                )}

                {!error && (!job || job.status === "pending" || job.status === "processing") && (
                    <PendingView job={job} mode={mode} />
                )}

                {!error && job?.status === "done" && mode === "detect" && (
                    <DetectResultView result={job.result as DetectResult} />
                )}

                {!error && job?.status === "done" && mode === "clean" && (
                    <CleanResultView result={job.result as CleanResult} jobId={jobId} downloadUrl={job.download_url} />
                )}

                {!error && job?.status === "failed" && (
                    <div className={styles.failedBody}>
                        <div className={styles.failedIcon}>✗</div>
                        <div className={styles.failedTitle}>Job failed</div>
                        <div className={styles.failedMsg}>{job.error ?? "An unknown error occurred during processing."}</div>
                        <button className={styles.retryBtn} onClick={onReset}>
                            Try another image
                        </button>
                    </div>
                )}
            </div>

            {!error && job?.status === "done" && (
                <div className={styles.nudgeWrapper}>
                    <LinkedInNudge />
                </div>
            )}
        </div>
    );
}

function PendingView({ job, mode }: { job: Job | null; mode: JobType }) {
    return (
        <div className={styles.pendingBody}>
            <div className={styles.progressTrack}>
                <div className={`${styles.progressBar} ${mode === "clean" ? styles.clean : ""}`} />
            </div>
            {job && (job.position !== undefined || job.eta_seconds !== undefined) ? (
                <div className={styles.queueInfo}>
                    {job.position !== undefined && (
                        <div className={styles.queueStat}>
                            <span className={styles.queueVal}>#{job.position}</span>
                            <span className={styles.queueLabel}>In queue</span>
                        </div>
                    )}
                    {job.position !== undefined && job.eta_seconds !== undefined && (
                        <div className={styles.queueDivider} />
                    )}
                    {job.eta_seconds !== undefined && (
                        <div className={styles.queueStat}>
                            <span className={styles.queueVal}>{formatEta(job.eta_seconds)}</span>
                            <span className={styles.queueLabel}>Est. wait</span>
                        </div>
                    )}
                </div>
            ) : null}
            <div className={styles.pendingMsg}>
                {job?.status === "processing"
                    ? mode === "detect"
                        ? "Scanning image for AI fingerprints…"
                        : "Stripping metadata and credentials…"
                    : "Waiting for a worker to pick up your job…"}
            </div>
            <div className={styles.pollNotice}>
                Checking for updates every 5 seconds<span className={styles.cursor}>_</span>
            </div>
        </div>
    );
}

function DetectResultView({ result }: { result: DetectResult }) {
    const isAi = result.is_ai;
    const conf = result.confidence ?? "none";

    return (
        <div className={styles.resultBody}>
            <div className={`${styles.verdict} ${isAi ? styles.aiTrue : styles.aiFalse}`}>
                <div className={styles.verdictIcon}>{isAi ? "⚠" : "✓"}</div>
                <div className={styles.verdictText}>
                    <div className={styles.verdictTitle}>
                        {isAi ? "AI-Generated Image Detected" : "Likely Human-Created"}
                    </div>
                    <div className={styles.verdictSub}>
                        {isAi
                            ? result.generator
                                ? `Attributed to: ${result.generator}`
                                : "No specific generator attributed"
                            : "No significant AI generation signals found"}
                    </div>
                </div>
                <span className={`${styles.confidenceBadge} ${styles[conf]}`}>{conf}</span>
            </div>

            <div className={styles.metaGrid}>
                <div className={styles.metaItem}>
                    <div className={styles.metaLabel}>File type</div>
                    <div className={styles.metaValue}>{result.file_type?.toUpperCase() ?? "—"}</div>
                </div>
                <div className={styles.metaItem}>
                    <div className={styles.metaLabel}>Confidence</div>
                    <div className={styles.metaValue}>{conf.charAt(0).toUpperCase() + conf.slice(1)}</div>
                </div>
            </div>

            {result.signals && result.signals.length > 0 && (
                <div className={styles.signalsSection}>
                    <div className={styles.sectionTitle}>Detection signals ({result.signals.length})</div>
                    <div className={styles.signalList}>
                        {result.signals.map((s, i) => (
                            <div key={i} className={styles.signalItem}>
                                <span className={styles.signalDot} />
                                <span>
                  <strong>{s.name}</strong>
                                    {s.description ? ` — ${s.description}` : ""}
                </span>
                            </div>
                        ))}
                    </div>
                </div>
            )}
        </div>
    );
}

function CleanResultView({
                             result,
                             jobId,
                             downloadUrl,
                         }: {
    result: CleanResult;
    jobId: string;
    downloadUrl?: string;
}) {
    const url = downloadUrl ?? getDownloadUrl(jobId);
    const pct = result.input_size > 0
        ? ((result.bytes_saved / result.input_size) * 100).toFixed(1)
        : "0.0";

    return (
        <div className={styles.resultBody}>
            <div className={styles.cleanStats}>
                <div className={styles.cleanStatCard}>
                    <div className={styles.cleanStatValue}>{formatBytes(result.output_size)}</div>
                    <div className={styles.cleanStatLabel}>Output size</div>
                </div>
                <div className={styles.cleanStatCard}>
                    <div className={styles.cleanStatValue}>{formatBytes(result.bytes_saved)}</div>
                    <div className={styles.cleanStatLabel}>Bytes stripped</div>
                </div>
                <div className={styles.cleanStatCard}>
                    <div className={styles.cleanStatValue}>{pct}%</div>
                    <div className={styles.cleanStatLabel}>Reduction</div>
                </div>
            </div>

            {result.removed && result.removed.length > 0 && (
                <div>
                    <div className={styles.sectionTitle}>Removed chunks ({result.removed.length})</div>
                    <div className={styles.removedList}>
                        {result.removed.map((item, i) => (
                            <div key={i} className={styles.removedItem}>
                                <div>
                                    <span className={styles.removedKind}>{item.kind}</span>
                                </div>
                                <div>
                                    <div className={styles.removedName}>{item.name}</div>
                                    <div className={styles.removedReason}>{item.reason}</div>
                                </div>
                                <div className={styles.removedSize}>{formatBytes(item.size)}</div>
                            </div>
                        ))}
                    </div>
                </div>
            )}

            <a href={url} download={`cleaned.${result.file_type}`} className={styles.downloadBtn}>
                Download cleaned image
            </a>
        </div>
    );
}