import styles from "./Features.module.css";

const features = [
  {
    icon: "⬡",
    title: "Multi-signal AI Detection",
    desc: "Detects C2PA Content Credentials embedded by LinkedIn, Adobe, and AI platforms. Cross-references EXIF inconsistencies, generative model fingerprints, and latent-space artifacts for a confidence-scored verdict.",
  },
  {
    icon: "◈",
    title: "Deep Metadata Stripping",
    desc: "Removes JUMBF chunks, C2PA Content Credentials, XMP sidecar data, and generator-embedded tags. If LinkedIn or another platform added an AI label to your image by mistake, Clean mode erases all traces.",
  },
  {
    icon: "○",
    title: "No Data Retention",
    desc: "Files and results auto-expire after 30 minutes. Nothing is logged, stored, or shared beyond your session. Zero data retention.",
  },
  {
    icon: "◎",
    title: "8 Image Formats Supported",
    desc: "PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF, and GIF — covering all major modern image types up to 20 MB.",
  },
];

export default function Features() {
  return (
      <section className={styles.section} aria-labelledby="features-heading">
        <div className={styles.dividerLabel}>
          <div className={styles.dividerLine} />
          <h2 id="features-heading" className={styles.dividerLabelText}>
            How it works
          </h2>
          <div className={styles.dividerLine} />
        </div>
        <ul className={styles.grid} role="list">
          {features.map((f) => (
              <li key={f.title} className={styles.featureCard}>
                <div className={styles.featureIcon} aria-hidden="true">{f.icon}</div>
                <div className={styles.featureBody}>
                  <h3 className={styles.featureTitle}>{f.title}</h3>
                  <p className={styles.featureDesc}>{f.desc}</p>
                </div>
              </li>
          ))}
        </ul>
      </section>
  );
}