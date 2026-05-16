import styles from "./Header.module.css";

export default function Header() {
  return (
    <header className={styles.header}>
      <div className={styles.logo}>
        <div className={styles.logoIcon}>
          <div className={styles.logoMark} />
        </div>
        <span className={styles.logoText}>
          Len<span>s</span>
        </span>
      </div>
      <div className={styles.badge}>
        <span className={styles.badgeDot} />
        System online
      </div>
    </header>
  );
}
