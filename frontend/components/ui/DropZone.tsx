"use client";

import { useCallback, useRef, useState } from "react";
import type { JobType } from "@/lib/types";
import { formatBytes } from "@/lib/api";
import styles from "./DropZone.module.css";

const ACCEPTED = ["image/png", "image/jpeg", "image/webp", "image/gif", "image/avif", "image/heic", "image/heif", "image/tiff"];
const MAX_SIZE = 20 * 1024 * 1024;

interface Props {
  mode: JobType;
  onSubmit: (file: File) => void;
  loading?: boolean;
}

export default function DropZone({ mode, onSubmit, loading }: Props) {
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const [dragging, setDragging] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  const handleFile = useCallback((f: File) => {
    setError(null);
    if (!ACCEPTED.includes(f.type) && !f.name.match(/\.(heic|heif|tiff?|avif)$/i)) {
      setError("Unsupported format. Try PNG, JPEG, WebP, HEIC, AVIF, GIF, or TIFF.");
      return;
    }
    if (f.size > MAX_SIZE) {
      setError("File too large. Maximum size is 20 MB.");
      return;
    }
    setFile(f);
    if (f.type.startsWith("image/") && !f.type.includes("tiff") && !f.type.includes("heic") && !f.type.includes("heif") && !f.type.includes("avif")) {
      const url = URL.createObjectURL(f);
      setPreview(url);
    } else {
      setPreview(null);
    }
  }, []);

  const handleDrop = useCallback(
      (e: React.DragEvent) => {
        e.preventDefault();
        setDragging(false);
        const dropped = e.dataTransfer.files[0];
        if (dropped) handleFile(dropped);
      },
      [handleFile]
  );

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const selected = e.target.files?.[0];
    if (selected) handleFile(selected);
  };

  const handleSubmit = () => {
    if (file && !loading) onSubmit(file);
  };

  const handleRemove = (e: React.MouseEvent) => {
    e.stopPropagation();
    setFile(null);
    setPreview(null);
    setError(null);
    if (inputRef.current) inputRef.current.value = "";
  };

  return (
      <div className={styles.wrapper}>
        <div
            className={`${styles.zone} ${styles[mode]} ${dragging ? styles.dragging : ""}`}
            onClick={() => !file && inputRef.current?.click()}
            onDragOver={(e) => { e.preventDefault(); setDragging(true); }}
            onDragLeave={() => setDragging(false)}
            onDrop={handleDrop}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => e.key === "Enter" && !file && inputRef.current?.click()}
            aria-label="Upload image"
        >
          {!file ? (
              <>
                <div className={styles.icon}>
                  {mode === "detect" ? "⬡" : "◈"}
                </div>
                <div className={styles.label}>
                  <strong className={styles.labelStrong}>
                    {dragging ? "Drop it here" : "Drop image or click to browse"}
                  </strong>
                  {mode === "detect"
                      ? "We'll analyze it for signs of AI generation"
                      : "We'll strip all hidden metadata and credentials"}
                </div>
                <span className={styles.formats}>
              PNG · JPEG · WebP · HEIC · AVIF · TIFF · GIF · up to 20 MB
            </span>
              </>
          ) : (
              <div style={{ width: "100%" }} onClick={(e) => e.stopPropagation()}>
                <div className={styles.preview}>
                  {preview ? (
                      // eslint-disable-next-line @next/next/no-img-element
                      <img src={preview} alt="Preview" className={styles.previewThumb} />
                  ) : (
                      <div className={`${styles.previewThumb} ${styles.icon}`} style={{ fontSize: "1rem" }}>
                        🖼
                      </div>
                  )}
                  <div className={styles.previewInfo}>
                    <div className={styles.previewName}>{file.name}</div>
                    <div className={styles.previewMeta}>
                      {formatBytes(file.size)} · {file.type || "image"}
                    </div>
                  </div>
                  <button className={styles.previewRemove} onClick={handleRemove} title="Remove">
                    ✕
                  </button>
                </div>
              </div>
          )}
          <input
              ref={inputRef}
              type="file"
              className={styles.input}
              accept={ACCEPTED.join(",")}
              onChange={handleChange}
          />
        </div>

        {error && <p className={styles.error}>{error}</p>}

        {file && (
            <button
                className={`${styles.submitBtn} ${styles[mode]}`}
                onClick={handleSubmit}
                disabled={loading}
            >
              {loading
                  ? "Submitting…"
                  : mode === "detect"
                      ? "Analyze image"
                      : "Strip metadata"}
            </button>
        )}
      </div>
  );
}