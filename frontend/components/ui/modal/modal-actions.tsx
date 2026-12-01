import type { ReactNode } from "react";

import styles from "./modal-actions.module.css";

export type ModalActionsProps = {
  children: ReactNode;
  compactOnNarrowScreens?: boolean;
};

export function ModalActions({
  children,
  compactOnNarrowScreens,
}: ModalActionsProps) {
  return (
    <div
      className={styles.actions}
      data-compact-on-narrow={compactOnNarrowScreens || undefined}
    >
      {children}
    </div>
  );
}
