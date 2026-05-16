import styles from "./Hero.module.css";

export default function Hero() {
    return (
        <section className={styles.hero}>
            <div className={styles.eyebrow}>AI Media Intelligence</div>
            <h1 className={styles.heading}>
                See what images <em>hide</em> from you
            </h1>
            <p className={styles.subheading}>
                Forensic-grade detection of AI-generated imagery. Invisible metadata
                stripped clean. Two tools, one mission — full transparency over your
                media.
            </p>
            <div className={styles.stats}>
                <div className={styles.stat}>
                    <span className={styles.statValue}>8</span>
                    <span className={styles.statLabel}>Formats</span>
                </div>
                <div className={styles.divider} />
                <div className={styles.stat}>
                    <span className={styles.statValue}>20 MB</span>
                    <span className={styles.statLabel}>Max size</span>
                </div>
                <div className={styles.divider} />
                <div className={styles.stat}>
                    <span className={styles.statValue}>&lt; 2s</span>
                    <span className={styles.statLabel}>Avg. detect</span>
                </div>
                <div className={styles.divider} />
                <div className={styles.stat}>
                    <span className={styles.statValue}>30 min</span>
                    <span className={styles.statLabel}>Auto-deleted</span>
                </div>
            </div>
        </section>
    );
}