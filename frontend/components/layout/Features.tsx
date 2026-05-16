import styles from "./Features.module.css";

const features = [
  {
    icon: "⬡",
    title: "Multi-signal detection",
    desc: "Analyzes C2PA markers, EXIF inconsistencies, generative model fingerprints, and latent-space artifacts.",
  },
  {
    icon: "◈",
    title: "Deep metadata stripping",
    desc: "Removes JUMBF chunks, Content Credentials, XMP sidecar data, and generator-embedded tags.",
  },
  {
    icon: "○",
    title: "Zero data retention",
    desc: "Files and results auto-expire after 30 minutes. Nothing is persisted beyond your session.",
  },
  {
    icon: "◎",
    title: "8 formats supported",
    desc: "PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF, and GIF — covering all major modern image types.",
  },
];

export default function Features() {
  return (
      <section className={styles.section}>
        <div className={styles.dividerLabel}>
          <div className={styles.dividerLine} />
          <span>How it works</span>
          <div className={styles.dividerLine} />
        </div>
        <div className={styles.grid}>
          {features.map((f) => (
              <div key={f.title} className={styles.featureCard}>
                <div className={styles.featureIcon}>{f.icon}</div>
                <div className={styles.featureBody}>
                  <div className={styles.featureTitle}>{f.title}</div>
                  <div className={styles.featureDesc}>{f.desc}</div>
                </div>
              </div>
          ))}
        </div>
      </section>
  );
}