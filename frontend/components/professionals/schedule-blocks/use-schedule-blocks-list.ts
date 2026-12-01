import { useEffect, useEffectEvent, useRef, useState } from "react";
import { DEFAULT_PAGE_SIZE, FIRST_PAGE_OFFSET } from "@/lib/api/pagination";
import {
  listScheduleBlocks,
  type ScheduleBlock,
  type ScheduleBlocksPage,
  type ScheduleBlocksQuery,
} from "@/lib/professionals/schedule-blocks-api";
import {
  isHistoryBlock,
  parseBlocksPage,
} from "@/lib/professionals/schedule-blocks";

type ListState =
  | { status: "loading" | "error" | "unauthorized" }
  | { status: "success"; page: ScheduleBlocksPage; refreshFailed?: boolean };
type PagePosition = {
  filter: ScheduleBlocksQuery["view"];
  offset: number;
  cursors: Record<number, string | undefined>;
};

export function useScheduleBlocksList(
  professionalId: string,
  onUnauthorized: () => void,
) {
  const [list, setList] = useState<ListState>({ status: "loading" });
  const [position, setPosition] = useState<PagePosition>({
    filter: "upcoming",
    offset: FIRST_PAGE_OFFSET,
    cursors: {},
  });
  const { filter, offset } = position;
  const cursor = position.cursors[offset];
  const [reload, setReload] = useState(0);
  const activeRead = useRef<AbortController | null>(null);
  const sessionInvalid = useRef(false);

  function invalidate() {
    sessionInvalid.current = true;
    activeRead.current?.abort();
    setList({ status: "unauthorized" });
    onUnauthorized();
  }
  const invalidateFromRead = useEffectEvent(invalidate);

  useEffect(() => {
    if (sessionInvalid.current) return;
    const controller = new AbortController();
    activeRead.current = controller;
    const query: ScheduleBlocksQuery = {
      view: filter,
      limit: DEFAULT_PAGE_SIZE,
      offset,
      cursor,
    };
    function reportReadFailure() {
      setList((current) =>
        current.status === "success"
          ? { ...current, refreshFailed: true }
          : { status: "error" },
      );
    }
    void listScheduleBlocks(professionalId, query, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        if (result.status === 401) {
          invalidateFromRead();
          return;
        }
        const page =
          result.state === "success" && result.status === 200
            ? parseBlocksPage(result.data, professionalId, query)
            : null;
        if (!page) {
          reportReadFailure();
          return;
        }
        if (offset > FIRST_PAGE_OFFSET && page.items.length === 0) {
          setList({ status: "loading" });
          setPosition((current) => ({
            ...current,
            offset: Math.max(FIRST_PAGE_OFFSET, offset - page.limit),
          }));
          return;
        }
        setList({ status: "success", page });
      })
      .catch(() => {
        if (!controller.signal.aborted) reportReadFailure();
      })
      .finally(() => {
        if (activeRead.current === controller) activeRead.current = null;
      });
    return () => controller.abort();
  }, [professionalId, filter, offset, cursor, reload]);

  function refresh() {
    activeRead.current?.abort();
    setReload((current) => current + 1);
  }

  function loadPage(nextOffset: number, nextFilter = filter) {
    setList({ status: "loading" });
    let cursors = nextFilter === filter ? position.cursors : {};
    if (
      nextFilter === filter &&
      nextOffset > offset &&
      list.status === "success"
    ) {
      cursors = { ...cursors, [nextOffset]: list.page.next_cursor };
    }
    setPosition({ filter: nextFilter, offset: nextOffset, cursors });
    refresh();
  }

  function reconcile(
    block: ScheduleBlock,
    needsRefresh: (block: ScheduleBlock, page: ScheduleBlocksPage) => boolean,
  ) {
    setList((current) =>
      current.status === "success"
        ? {
            ...current,
            page: pageAfterWrite(current.page, block),
            refreshFailed: false,
          }
        : current,
    );
    if (
      activeRead.current ||
      (list.status === "success" && needsRefresh(block, list.page))
    ) {
      refresh();
    }
  }

  function removeUnavailable(blockId: string) {
    setList((current) =>
      current.status === "success"
        ? { ...current, page: pageWithoutBlock(current.page, blockId) }
        : current,
    );
    refresh();
  }

  return {
    list,
    filter,
    offset,
    loadPage,
    reconcile,
    removeUnavailable,
    invalidate,
    isUnauthorized: () => sessionInvalid.current,
  };
}

function pageWithoutBlock(page: ScheduleBlocksPage, blockId: string) {
  return { ...page, items: page.items.filter((item) => item.id !== blockId) };
}

function pageAfterWrite(
  page: ScheduleBlocksPage,
  block: ScheduleBlock,
): ScheduleBlocksPage {
  if (isHistoryBlock(block)) return pageWithoutBlock(page, block.id);
  const present = page.items.some((item) => item.id === block.id);
  // A later page does not know the intervals that precede its first item.
  if (!present && page.offset !== FIRST_PAGE_OFFSET) return page;
  const items = [...page.items.filter((item) => item.id !== block.id), block];
  items.sort(
    (left, right) =>
      Date.parse(left.starts_at) - Date.parse(right.starts_at) ||
      left.id.localeCompare(right.id),
  );
  const visibleItems = items.slice(0, page.limit);
  const oldLast = page.items.at(-1);
  const last = visibleItems.at(-1);
  // If a local insert or reorder changes the boundary, wait for the API to
  // provide a cursor for the confirmed page before offering Next again.
  const cursorStale =
    page.next_cursor !== undefined &&
    (last?.id !== oldLast?.id || last?.starts_at !== oldLast?.starts_at);
  return {
    ...page,
    items: visibleItems,
    has_more: !cursorStale && (page.has_more || items.length > page.limit),
    next_cursor: cursorStale ? undefined : page.next_cursor,
  };
}
