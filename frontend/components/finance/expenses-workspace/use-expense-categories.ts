import { useCallback, useEffect, useEffectEvent, useState } from "react";

import {
  isExpenseCategoriesResponse,
  listExpenseCategories,
  type ExpenseCategory,
} from "@/lib/finance/expenses";

type CategoriesRead =
  | { status: "loading" | "error" }
  | {
      status: "success";
      categories: readonly ExpenseCategory[];
      canWrite: boolean;
    };

/** Reads the categories when mounted. Accept applies a confirmed change without reading again. */
export function useExpenseCategories(
  onSessionRefused: (requiresPasswordChange: boolean) => void,
) {
  const [attempt, setAttempt] = useState(0);
  const [read, setRead] = useState<CategoriesRead>({ status: "loading" });
  const refuseSession = useEffectEvent(onSessionRefused);

  useEffect(() => {
    const controller = new AbortController();
    void listExpenseCategories(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        const requiresPassword =
          result.state === "error" &&
          result.error.code === "password_change_required";
        if (result.status === 401 || requiresPassword) {
          refuseSession(requiresPassword);
          return;
        }
        setRead(
          result.state === "success" && isExpenseCategoriesResponse(result.data)
            ? {
                status: "success",
                categories: result.data.categories,
                canWrite: result.data.can_write,
              }
            : { status: "error" },
        );
      })
      .catch(() => {
        if (!controller.signal.aborted) setRead({ status: "error" });
      });
    return () => controller.abort();
  }, [attempt]);

  const reload = useCallback(() => {
    setRead({ status: "loading" });
    setAttempt((current) => current + 1);
  }, []);

  const accept = useCallback((category: ExpenseCategory) => {
    setRead((current) =>
      current.status === "success"
        ? {
            ...current,
            categories: [
              ...current.categories.filter((item) => item.id !== category.id),
              category,
            ].sort(byKindAndName),
          }
        : current,
    );
  }, []);

  return { read, reload, accept };
}

/** Keeps the order of the API: the fixed default categories, then the custom ones by name. */
function byKindAndName(first: ExpenseCategory, second: ExpenseCategory) {
  if (first.kind !== second.kind) return first.kind === "default" ? -1 : 1;
  return first.kind === "default"
    ? 0
    : first.name.localeCompare(second.name, "pt-BR");
}
