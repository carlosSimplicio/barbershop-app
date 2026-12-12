import { FIRST_PAGE_OFFSET, MAX_PAGE_OFFSET } from "@/lib/api/pagination";

import { Button } from "../button/button";
import styles from "./page-navigation.module.css";

export type PageNavigationProps = {
  label: string;
  page: { limit: number; offset: number; has_more: boolean };
  busy?: boolean;
  onPageChange: (offset: number) => void;
};

export function PageNavigation({
  label,
  page,
  busy,
  onPageChange,
}: PageNavigationProps) {
  return (
    <nav aria-label={label} className={styles.pagination}>
      <Button
        disabled={busy || page.offset === FIRST_PAGE_OFFSET}
        onClick={() =>
          onPageChange(Math.max(FIRST_PAGE_OFFSET, page.offset - page.limit))
        }
      >
        Anterior
      </Button>
      <span aria-live="polite">
        Página {Math.floor(page.offset / page.limit) + 1}
      </span>
      <Button
        disabled={
          busy || !page.has_more || page.offset > MAX_PAGE_OFFSET - page.limit
        }
        onClick={() => onPageChange(page.offset + page.limit)}
      >
        Próxima
      </Button>
    </nav>
  );
}
