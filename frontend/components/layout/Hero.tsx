import styles from "./Hero.module.css";

export default function Hero() {
    return (
        <section className={styles.hero} aria-labelledby="hero-heading">
            <p className={styles.eyebrow} aria-hidden="true">
                AI Media Intelligence
            </p>

            <h1 id="hero-heading" className={styles.heading}>
                Detect AI Images &amp; <em>Strip</em> Hidden Metadata
            </h1>

            <p className={styles.subheading}>
                LinkedIn, Adobe, and other platforms embed <strong>C2PA Content Credentials</strong> into
                AI-generated images — invisible metadata that tags your image as synthetic.
                Lens detects these markers and, if it was added by mistake, strips them completely.
                No account. No storage. Auto-deleted in 30 minutes.
            </p>

            <dl className={styles.stats} aria-label="Key statistics">
                <div className={styles.stat}>
                    <dt className={styles.statLabel}>Formats</dt>
                    <dd className={styles.statValue}>8</dd>
                </div>
                <div className={styles.divider} aria-hidden="true" />
                <div className={styles.stat}>
                    <dt className={styles.statLabel}>Max size</dt>
                    <dd className={styles.statValue}>20 MB</dd>
                </div>
                <div className={styles.divider} aria-hidden="true" />
                <div className={styles.stat}>
                    <dt className={styles.statLabel}>Avg. detect</dt>
                    <dd className={styles.statValue}>&lt; 2s</dd>
                </div>
                <div className={styles.divider} aria-hidden="true" />
                <div className={styles.stat}>
                    <dt className={styles.statLabel}>Auto-deleted</dt>
                    <dd className={styles.statValue}>30 min</dd>
                </div>
            </dl>
        </section>
    );
}