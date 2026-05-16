"use client";

import type { JobType } from "@/lib/types";
import styles from "./ModeSelector.module.css";

interface Props {
  mode: JobType;
  onChange: (mode: JobType) => void;
}

export default function ModeSelector({ mode, onChange }: Props) {
  return (
    <div className={styles.container}>
      <div className={styles.tabs} role="tablist">
        <button
          role="tab"
          aria-selected={mode === "detect"}
          className={`${styles.tab} ${styles.detect} ${mode === "detect" ? styles.active : ""}`}
          onClick={() => onChange("detect")}
        >
          <div className={styles.tabIcon}>⬡</div>
          <span className={styles.tabTitle}>Detect</span>
          <span className={styles.tabDesc}>
            Is this image AI-generated? Find out with confidence scoring.
          </span>
        </button>
        <button
          role="tab"
          aria-selected={mode === "clean"}
          className={`${styles.tab} ${styles.clean} ${mode === "clean" ? styles.active : ""}`}
          onClick={() => onChange("clean")}
        >
          <div className={styles.tabIcon}>◈</div>
          <span className={styles.tabTitle}>Clean</span>
          <span className={styles.tabDesc}>
            Strip C2PA credentials, EXIF data, and hidden metadata.
          </span>
        </button>
      </div>
    </div>
  );
}
