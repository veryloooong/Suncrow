"use client";

import * as React from "react";

import { ImageOffIcon, LoaderCircleIcon } from "lucide-react";

import { t } from "@/i18n";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";

export function ArtifactImage({
  artifactId,
  alt,
  className,
  expandable = false,
  deferLoad = false,
  thumbnail = false,
}: {
  artifactId: number;
  alt: string;
  className?: string;
  expandable?: boolean;
  /**
   * Wait until the placeholder is near the viewport before fetching. The
   * asset table renders dozens of thumbnails, and each screenshot can be
   * several megabytes; fetching every row on mount makes the page slow and
   * the artifact endpoint busy for no benefit.
   */
  deferLoad?: boolean;
  /** Fetch the small list thumbnail instead of the full screenshot. */
  thumbnail?: boolean;
}) {
  const [src, setSrc] = React.useState<string | null>(null);
  const [failed, setFailed] = React.useState(false);
  const [decodeFailed, setDecodeFailed] = React.useState(false);
  const [failure, setFailure] = React.useState("");
  const [visible, setVisible] = React.useState(!deferLoad);
  const hostRef = React.useRef<HTMLSpanElement | null>(null);

  React.useEffect(() => {
    if (!deferLoad || visible) return;
    const node = hostRef.current;
    if (!node || typeof IntersectionObserver === "undefined") {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { rootMargin: "240px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [deferLoad, visible]);

  React.useEffect(() => {
    if (!visible) return;
    let active = true;
    let objectURL = "";
    setSrc(null);
    setFailed(false);
    setDecodeFailed(false);
    setFailure("");
    api
      .scanArtifactBlob(artifactId, true, thumbnail)
      .then((blob) => {
        if (!active) return;
        objectURL = URL.createObjectURL(blob);
        setSrc(objectURL);
      })
      .catch((error: unknown) => {
        if (active) {
          setFailed(true);
          setFailure(error instanceof Error ? error.message : String(error));
        }
      });
    return () => {
      active = false;
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [artifactId, visible, thumbnail]);

  if (!visible) {
    return <span ref={hostRef} className={cn("block bg-muted/30", className)} aria-hidden />;
  }

  if (failed || decodeFailed) {
    return (
      <span
        title={failure || t("The stored screenshot is empty or no longer readable.")}
        className={cn(
          "flex items-center justify-center gap-1 bg-muted/40 text-[10px] text-muted-foreground",
          className,
        )}
      >
        <ImageOffIcon className="size-3.5" />
        {decodeFailed ? t("Screenshot unavailable") : t("No preview")}
      </span>
    );
  }
  if (!src) {
    return (
      <span className={cn("flex items-center justify-center bg-muted/30", className)}>
        <LoaderCircleIcon className="size-3.5 animate-spin text-muted-foreground" />
      </span>
    );
  }
  // Blob URLs are authenticated fetches; a raw <img src="/api/..."> cannot
  // carry the bearer token and would always render as a broken image.
  if (expandable) {
    return (
      <button
        type="button"
        className={cn("block cursor-zoom-in", className)}
        onClick={(event) => {
          event.stopPropagation();
          window.open(src, "_blank", "noopener,noreferrer");
        }}
      >
        <img
          src={src}
          alt={alt}
          loading="lazy"
          className="h-full w-full object-contain"
          onError={() => setDecodeFailed(true)}
        />
      </button>
    );
  }
  return <img src={src} alt={alt} loading="lazy" className={className} onError={() => setDecodeFailed(true)} />;
}
