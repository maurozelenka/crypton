import { useEffect, useMemo, useState } from "react";
export type ModelFamily =
  | "llama"
  | "deepseek"
  | "qwen"
  | "mistral"
  | "gemma"
  | "openai"
  | "claude"
  | "gemini"
  | "codex"
  | "openrouter"
  | "generic";

export type CatalogModel = {
  name: string;
  label: string;
  rawName: string;
  params: string;
  size: number;
  ram: number;
  ugi: number | null;
  score: number;
  answers: string;
  thinking: boolean;
  vision: boolean;
  tools?: boolean;
  bestPick?: boolean;
  context?: string;
  family: ModelFamily;
  live?: boolean;
  updatedAt?: string;
};

export const filters = [
  ["pc", "For your PC"],
  ["gpu", "GPU"],
  ["tools", "Agent"],
  ["vision", "Vision"],
  ["all", "All"],
  ["new", "New"],
  ["favorites", "Saved"],
] as const;
export type Filter = (typeof filters)[number][0];

function searchKey(value: string) {
  return value.toLowerCase().replace(/[-_./:]+/g, " ");
}

export function useModelCatalog({
  models,
  browsing,
  query,
  catalogFilter,
  sortBy,
  effectiveRam,
  detectedVramGb,
  reportError,
}: {
  models: { name: string; size?: number }[];
  browsing: boolean;
  query: string;
  catalogFilter: Filter;
  sortBy: "recommended" | "smallest" | "largest";
  effectiveRam: number;
  detectedVramGb?: number;
  reportError: (message: string) => void;
}) {
  const liveMode = catalogFilter === "new";
  const [catalogItems, setCatalogItems] = useState<CatalogModel[]>([]);
  const [liveModels, setLiveModels] = useState<CatalogModel[]>([]);
  const [loadingLive, setLoadingLive] = useState(false);
  const [savedLive, setSavedLive] = useState<CatalogModel[]>(() => {
    try {
      const entries = JSON.parse(localStorage.getItem("crypton.savedLiveModels") || "[]");
      return Array.isArray(entries)
        ? entries.filter(
            (item) => item?.live && typeof item.name === "string" && typeof item.label === "string",
          )
        : [];
    } catch {
      return [];
    }
  });
  const [favoriteModels, setFavoriteModels] = useState<string[]>(() => {
    try {
      const raw = localStorage.getItem("crypton.favoriteModels");
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) return parsed;
      }
    } catch {
      /* ignore */
    }
    return [];
  });
  const toggleFavorite = (item: CatalogModel) => {
    const saved = favoriteModels.includes(item.name);
    const next = saved ? favoriteModels.filter((name) => name !== item.name) : [...favoriteModels, item.name];
    const live = savedLive.filter((model) => model.name !== item.name);
    if (!saved && item.live) live.push(item);
    setFavoriteModels(next);
    setSavedLive(live);
    try {
      localStorage.setItem("crypton.favoriteModels", JSON.stringify(next));
      localStorage.setItem("crypton.savedLiveModels", JSON.stringify(live));
    } catch {
      reportError("Favorites could only be saved for this session.");
    }
  };

  useEffect(() => {
    if (!browsing || catalogItems.length) return;
    let active = true;
    const controller = new AbortController();
    const synced = fetch("/api/catalog/synced", { signal: controller.signal })
      .then((response) => (response.ok ? response.json() : null))
      .catch(() => null);
    import("@/data/uncensored-catalog.json")
      .then(async ({ default: offline }) => {
        if (!active) return;
        setCatalogItems(offline as CatalogModel[]);
        const data = await synced;
        if (active && Array.isArray(data?.models) && data.models.length > offline.length) {
          setCatalogItems(data.models);
        }
      })
      .catch(async () => {
        const data = await synced;
        if (active && Array.isArray(data?.models)) setCatalogItems(data.models);
      });
    return () => {
      active = false;
      controller.abort();
    };
  }, [browsing]);

  const [liveError, setLiveError] = useState(false);
  useEffect(() => {
    setLiveModels([]);
    setLoadingLive(false);
    setLiveError(false);
    if (!browsing || (!liveMode && query.length < 3) || catalogFilter === "favorites") return;
    const controller = new AbortController();
    const timer = window.setTimeout(
      async () => {
        setLoadingLive(true);
        try {
          const url = query ? "/api/catalog/live?q=" + encodeURIComponent(query) : "/api/catalog/live";
          const response = await fetch(url, { signal: controller.signal });
          if (!response.ok) throw Error("Live search unavailable");
          const data = await response.json();
          if (!controller.signal.aborted && Array.isArray(data.models)) setLiveModels(data.models);
        } catch {
          if (!controller.signal.aborted) setLiveError(true);
        } finally {
          if (!controller.signal.aborted) setLoadingLive(false);
        }
      },
      query ? 350 : 0,
    );
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [browsing, liveMode, query, catalogFilter]);

  const installedNames = useMemo(() => new Set(models.map((m) => m.name.toLowerCase())), [models]);
  const words = useMemo(() => searchKey(query).split(/\s+/), [query]);
  const installed = useMemo(
    () => models.filter((m) => words.every((word) => searchKey(m.name).includes(word))),
    [models, words],
  );
  const availableToDownload = useMemo(() => {
    const seen = new Set(installedNames);
    const results: CatalogModel[] = [];
    const source = liveMode
      ? liveModels
      : [...catalogItems, ...(catalogFilter === "favorites" ? savedLive : liveModels)];
    for (const item of source) {
      const name = item.name.toLowerCase();
      if (seen.has(name)) continue;
      const text = searchKey([name, item.label, item.rawName, item.params, item.family].join(" "));
      if (!words.every((word) => text.includes(word))) continue;
      if (catalogFilter === "pc" && !(item.ram > 0 && item.ram <= effectiveRam)) continue;
      if (catalogFilter === "gpu" && !(detectedVramGb && item.size > 0 && item.size <= detectedVramGb - 0.5))
        continue;
      if (catalogFilter === "tools" && !item.tools) continue;
      if (catalogFilter === "vision" && !item.vision) continue;
      if (catalogFilter === "favorites" && !favoriteModels.includes(item.name)) continue;
      seen.add(name);
      results.push(item);
    }
    if (sortBy === "smallest") results.sort((a, b) => (a.size || Infinity) - (b.size || Infinity));
    if (sortBy === "largest") results.sort((a, b) => b.size - a.size);
    return results;
  }, [
    installedNames,
    catalogFilter,
    sortBy,
    effectiveRam,
    detectedVramGb,
    words,
    catalogItems,
    liveMode,
    liveModels,
    favoriteModels,
    savedLive,
  ]);

  const loading = liveMode ? loadingLive : !catalogItems.length || loadingLive;

  return {
    catalogItems,
    installedNames,
    installed,
    availableToDownload,
    loading,
    liveError,
    favoriteModels,
    toggleFavorite,
  };
}
