import styles from "./Footer.module.css";

export default function Footer() {
  return (
    <footer className={styles.footer}>
      <span className={styles.left}>Lens — AI Media Intelligence</span>
      <div className={styles.right}>
        <span>No tracking</span>
        <span className={styles.dot} />
        <span>No storage</span>
        <span className={styles.dot} />
        <span>Open pipeline</span>
      </div>
    </footer>
  );
}
