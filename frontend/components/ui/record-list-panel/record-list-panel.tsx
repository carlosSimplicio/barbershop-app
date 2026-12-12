"use client";

import type { Key, ReactNode, Ref } from "react";

import { Button } from "../button/button";
import { Feedback } from "../feedback/feedback";
import { IconButton } from "../icon-button/icon-button";
import { PageNavigation } from "../page-navigation/page-navigation";
import { RecordList } from "../record-list/record-list";
import styles from "./record-list-panel.module.css";

export type RecordListView<T> =
  | { status: "loading" | "error" | "unauthorized" }
  | {
      status: "success";
      page: {
        items: readonly T[];
        limit: number;
        offset: number;
        has_more: boolean;
      };
    };

export type RecordListPanelProps<T> = {
  ref?: Ref<HTMLElement>;
  title: string;
  label: string;
  paginationLabel: string;
  view: RecordListView<T>;
  busy: boolean;
  messages: {
    loading: string;
    empty: string;
    errorTitle: string;
    errorDescription: string;
  };
  getKey: (record: T) => Key;
  renderItem: (record: T) => ReactNode;
  onRefresh: () => void;
  onPageChange: (offset: number) => void;
};

export function RecordListPanel<T>({
  ref,
  title,
  label,
  paginationLabel,
  view,
  busy,
  messages,
  getKey,
  renderItem,
  onRefresh,
  onPageChange,
}: RecordListPanelProps<T>) {
  if (view.status === "unauthorized") return null;

  return (
    <section
      ref={ref}
      tabIndex={-1}
      aria-label={label}
      aria-busy={view.status === "loading"}
      className={styles.panel}
    >
      <div className={styles.heading}>
        <h2>{title}</h2>
        <IconButton
          aria-label="Atualizar lista"
          title="Atualizar lista"
          onClick={onRefresh}
          disabled={busy || view.status === "loading"}
        >
          <svg aria-hidden="true" viewBox="0 0 24 24">
            <path d="M3 12a9 9 0 0 1 15.36-6.36L21 8M21 3v5h-5M21 12a9 9 0 0 1-15.36 6.36L3 16M3 21v-5h5" />
          </svg>
        </IconButton>
      </div>
      {view.status === "loading" ? (
        <p role="status" aria-live="polite" className={styles.loading}>
          {messages.loading}
        </p>
      ) : null}
      {view.status === "error" ? (
        <Feedback
          variant="error"
          title={messages.errorTitle}
          action={
            <Button disabled={busy} onClick={onRefresh}>
              Tentar novamente
            </Button>
          }
        >
          {messages.errorDescription}
        </Feedback>
      ) : null}
      {view.status === "success" ? (
        <>
          <RecordList
            className={styles.scrollArea}
            role="region"
            aria-label={title}
            tabIndex={0}
            items={view.page.items}
            getKey={getKey}
            label={title}
            emptyMessage={messages.empty}
            renderItem={renderItem}
          />
          <PageNavigation
            label={paginationLabel}
            page={view.page}
            busy={busy}
            onPageChange={onPageChange}
          />
        </>
      ) : null}
    </section>
  );
}
