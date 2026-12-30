import React, {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import useResizeObserver from "@react-hook/resize-observer";
import cx from "classnames";
import * as GQL from "src/core/generated-graphql";
import { LoadingIndicator } from "src/components/Shared/LoadingIndicator";
import { useDebounce } from "src/hooks/debounce";

const ZOOM_STEP = 1.1;
const ZOOM_FACTOR = 700;
const SCROLL_GROUP_THRESHOLD = 8;
const SCROLL_GROUP_EXIT_THRESHOLD = 4;
const SCROLL_INFINITE_THRESHOLD = 10;
const SCROLL_PAN_STEP = 75;
const SCROLL_PAN_FACTOR = 2;

const MAX_ZOOM = 10;
// Zooming far into a very large image can exhaust the memory of a phone or
// tablet and crash the tab.
const LARGE_IMAGE_PIXELS = 30_000_000;
const LARGE_IMAGE_MAX_ZOOM_PHONE = 5;
const LARGE_IMAGE_MAX_ZOOM_TABLET = 10;
const PHONE_MAX_WIDTH = 600;
// The first zoom into a large image can block the browser for seconds.
const MIN_BUSY_MS = 400;

const MOUSE_CLICK_MS = 200;
const MOUSE_SLOP = 3; // px a press may move and still be a click
const TOUCH_SLOP = 10; // px a press may move and still be a tap
const SWIPE_DISTANCE = 60; // px
const SWIPE_VELOCITY = 0.3; // px/ms, for flicks shorter than SWIPE_DISTANCE
const DOUBLE_TAP_MS = 300;
const DOUBLE_TAP_DISTANCE = 30; // px between the two taps
const ZOOMED_THRESHOLD = 0.05; // how far from 1 counts as zoomed

const CLASSNAME = "Lightbox";
const CLASSNAME_CAROUSEL = `${CLASSNAME}-carousel`;
const CLASSNAME_IMAGE = `${CLASSNAME_CAROUSEL}-image`;

function calculateDefaultZoom(
  width: number,
  height: number,
  boundWidth: number,
  boundHeight: number,
  displayMode: GQL.ImageLightboxDisplayMode,
  scaleUp: boolean
) {
  // set initial zoom level based on options
  let xZoom: number;
  let yZoom: number;
  let newZoom = 1;
  switch (displayMode) {
    case GQL.ImageLightboxDisplayMode.FitXy:
      xZoom = boundWidth / width;
      yZoom = boundHeight / height;

      if (!scaleUp) {
        xZoom = Math.min(xZoom, 1);
        yZoom = Math.min(yZoom, 1);
      }
      newZoom = Math.min(xZoom, yZoom);
      break;
    case GQL.ImageLightboxDisplayMode.FitX:
      newZoom = boundWidth / width;

      if (!scaleUp) {
        newZoom = Math.min(newZoom, 1);
      }
      break;
    case GQL.ImageLightboxDisplayMode.Original:
      newZoom = 1;
      break;
  }

  return newZoom;
}

interface IDimension {
  width: number;
  height: number;
}

interface IPoint {
  x: number;
  y: number;
}

type Gesture =
  // a press that may still become a click, tap, pan or swipe
  | { kind: "press"; start: IPoint; time: number; mouse: boolean }
  | { kind: "pan"; last: IPoint }
  | { kind: "swipe"; axis: "x" | "y"; start: IPoint; time: number }
  // the fingers and the image as they were when the pinch began
  | {
      kind: "pinch";
      distance: number;
      middle: IPoint;
      zoom: number;
      offset: IPoint;
    };

function getMaxZoom(pixels: number, fitScale: number) {
  if (
    pixels > LARGE_IMAGE_PIXELS &&
    window.matchMedia("(pointer: coarse)").matches
  ) {
    return Math.min(window.screen.width, window.screen.height) < PHONE_MAX_WIDTH
      ? LARGE_IMAGE_MAX_ZOOM_PHONE
      : LARGE_IMAGE_MAX_ZOOM_TABLET;
  }
  // always allow zooming to native size
  return Math.max(MAX_ZOOM, 1 / fitScale);
}

function distance(a: IPoint, b: IPoint) {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

function clamp(v: number, limit: number) {
  return Math.min(Math.max(v, -limit), limit);
}

function isMedia(target: EventTarget) {
  return target instanceof Element && target.matches("img, video");
}

// Tracks the size of an element, including window resizes and device rotation.
function useDimensions(ref: React.RefObject<HTMLElement>): IDimension {
  const [dimensions, setDimensions] = useState({ width: 0, height: 0 });

  const measure = useCallback(() => {
    if (!ref.current) return;
    const { width, height } = ref.current.getBoundingClientRect();
    setDimensions((d) =>
      d.width === width && d.height === height ? d : { width, height }
    );
  }, [ref]);

  // measure before the first paint, so that the image is never shown unfitted
  useLayoutEffect(measure, [measure]);
  // debounced, as rotating a device reports many intermediate sizes
  useResizeObserver(ref, useDebounce(measure, 120));

  return dimensions;
}

interface IProps {
  src: string;
  width: number;
  height: number;
  displayMode: GQL.ImageLightboxDisplayMode;
  scaleUp: boolean;
  scrollMode: GQL.ImageLightboxScrollMode;
  resetPosition?: boolean;
  zoom: number;
  scrollAttemptsBeforeChange: number;
  // these refs must be outside of LightboxImage,
  // since they need to be shared between all LightboxImages
  firstScroll: React.MutableRefObject<number | null>;
  inScrollGroup: React.MutableRefObject<boolean>;
  current: boolean;
  // set to true to align image with bottom instead of top
  alignBottom?: boolean;
  setZoom: (v: number) => void;
  debouncedScrollReset: () => void;
  onLeft: () => void;
  onRight: () => void;
  onDelete?: () => void;
  onClose: () => void;
  // false if there is no other image to swipe to
  navigationEnabled: boolean;
  isVideo: boolean;
}

export const LightboxImage: React.FC<IProps> = ({
  src,
  width,
  height,
  displayMode,
  scaleUp,
  scrollMode,
  resetPosition,
  zoom: requestedZoom,
  scrollAttemptsBeforeChange,
  firstScroll,
  inScrollGroup,
  current,
  alignBottom,
  setZoom,
  debouncedScrollReset,
  onLeft,
  onRight,
  onDelete,
  onClose,
  navigationEnabled,
  isVideo,
}) => {
  const container = useRef<HTMLDivElement>(null);
  const box = useDimensions(container);
  const [imageWidth, setImageWidth] = useState(width);
  const [imageHeight, setImageHeight] = useState(height);
  const dimensionsProvided = width > 0 && height > 0;

  // The image is centred in the box; this is how far it is moved from there.
  const [requestedOffset, setOffset] = useState<IPoint>({ x: 0, y: 0 });

  const pointers = useRef(new Map<number, IPoint>());
  const gesture = useRef<Gesture | null>(null);
  const lastTap = useRef<{ point: IPoint; time: number } | null>(null);

  const [pinching, setPinching] = useState(false);
  const [busy, setBusy] = useState(false);
  const zoomedIn = useRef(false);

  const scrollAttempts = useRef(0);

  useEffect(() => {
    const video = container.current?.querySelector("video");
    if (!video) return;

    if (current) {
      // the browser may refuse to play before the user has interacted
      video.play().catch(() => {});
    } else {
      video.pause();
    }
  }, [current]);

  useEffect(() => {
    if (dimensionsProvided) {
      return;
    }
    let mounted = true;
    const img = new Image();
    function onLoad() {
      if (mounted) {
        setImageWidth(img.width);
        setImageHeight(img.height);
      }
    }

    img.onload = onLoad;
    img.src = src;

    return () => {
      mounted = false;
    };
  }, [src, dimensionsProvided]);

  const ready = !!(imageWidth && imageHeight && box.width && box.height);
  // zoom is relative to this scale
  const fitScale = ready
    ? calculateDefaultZoom(
        imageWidth,
        imageHeight,
        box.width,
        box.height,
        displayMode,
        scaleUp
      )
    : 1;
  const isLargeImage = imageWidth * imageHeight > LARGE_IMAGE_PIXELS;
  const maxZoom = getMaxZoom(imageWidth * imageHeight, fitScale);
  const zoom = Math.min(requestedZoom, maxZoom);
  const scale = fitScale * zoom;

  // how far the image can move either way before its edge enters the box
  const getLimits = useCallback(
    (s: number) => ({
      x: Math.max(0, (imageWidth * s - box.width) / 2),
      y: Math.max(0, (imageHeight * s - box.height) / 2),
    }),
    [imageWidth, imageHeight, box]
  );

  const limits = getLimits(scale);
  const offset = {
    x: clamp(requestedOffset.x, limits.x),
    y: clamp(requestedOffset.y, limits.y),
  };

  const getInitialOffset = useCallback(
    (s: number) => {
      if (displayMode === GQL.ImageLightboxDisplayMode.FitXy) {
        return { x: 0, y: 0 };
      }
      const { y } = getLimits(s);
      return { x: 0, y: alignBottom ? -y : y };
    },
    [displayMode, alignBottom, getLimits]
  );

  // Place the image initially, and again whenever this key changes.
  const placementKey = `${displayMode}|${scaleUp}|${alignBottom}|${resetPosition}`;
  const placement = useRef<{
    key: string;
    box: IDimension;
    fitScale: number;
    limitY: number;
  } | null>(null);

  useLayoutEffect(() => {
    if (!ready) return;

    const previous = placement.current;
    const limitY = getLimits(scale).y;
    placement.current = { key: placementKey, box, fitScale, limitY };

    if (previous?.key !== placementKey) {
      setOffset(getInitialOffset(scale));
      scrollAttempts.current = alignBottom
        ? scrollAttemptsBeforeChange
        : -scrollAttemptsBeforeChange;
    } else if (previous.box !== box) {
      if (zoom > 1) {
        // keep showing the image at the same size
        setZoom(Math.max(1, (zoom * previous.fitScale) / fitScale));
      } else {
        // keep the same part of the image centred, unless it was at its start
        const ratio = fitScale / previous.fitScale;
        setOffset((o) =>
          o.y >= previous.limitY
            ? { x: o.x * ratio, y: limitY }
            : { x: o.x * ratio, y: o.y * ratio }
        );
      }
    }
  }, [
    ready,
    placementKey,
    box,
    fitScale,
    scale,
    zoom,
    setZoom,
    alignBottom,
    scrollAttemptsBeforeChange,
    getLimits,
    getInitialOffset,
  ]);

  function panBy(dx: number, dy: number) {
    // moves can arrive faster than renders, so build on the pending offset
    setOffset((o) => ({
      x: clamp(clamp(o.x, limits.x) + dx, limits.x),
      y: clamp(clamp(o.y, limits.y) + dy, limits.y),
    }));
  }

  function getScrollMode(ev: React.WheelEvent) {
    if (ev.shiftKey) {
      switch (scrollMode) {
        case GQL.ImageLightboxScrollMode.Zoom:
          return GQL.ImageLightboxScrollMode.PanY;
        case GQL.ImageLightboxScrollMode.PanY:
          return GQL.ImageLightboxScrollMode.Zoom;
      }
    }

    return scrollMode;
  }

  function onContainerScroll(ev: React.WheelEvent) {
    // don't zoom if mouse isn't over image
    if (getScrollMode(ev) === GQL.ImageLightboxScrollMode.PanY) {
      onImageScroll(ev);
    }
  }

  function onLeftScroll(
    ev: React.WheelEvent,
    scrollable: boolean,
    infinite: boolean
  ) {
    if (infinite) {
      // for infinite scrolls, only change once per scroll "group"
      if (ev.deltaY <= -SCROLL_GROUP_THRESHOLD) {
        if (!inScrollGroup.current) {
          onLeft();
        }
      }
    } else {
      // #2535 - require additional scrolls before changing page
      if (
        !scrollable ||
        scrollAttempts.current <= -scrollAttemptsBeforeChange
      ) {
        scrollAttempts.current = 0;
        onLeft();
      } else {
        scrollAttempts.current--;
      }
    }
  }

  function onRightScroll(
    ev: React.WheelEvent,
    scrollable: boolean,
    infinite: boolean
  ) {
    if (infinite) {
      // for infinite scrolls, only change once per scroll "group"
      if (ev.deltaY >= SCROLL_GROUP_THRESHOLD) {
        if (!inScrollGroup.current) {
          onRight();
        }
      }
    } else {
      // #2535 - require additional scrolls before changing page
      if (!scrollable || scrollAttempts.current >= scrollAttemptsBeforeChange) {
        scrollAttempts.current = 0;
        onRight();
      } else {
        scrollAttempts.current++;
      }
    }
  }

  function onImageScrollPanY(ev: React.WheelEvent, infinite: boolean) {
    if (!current) return;

    const maxY = limits.y;
    const minY = -limits.y;
    const positionY = offset.y;

    const scrollable = limits.y > 0;

    let newPositionY: number;
    if (infinite) {
      newPositionY = positionY - ev.deltaY / SCROLL_PAN_FACTOR;
    } else {
      newPositionY =
        positionY + (ev.deltaY < 0 ? SCROLL_PAN_STEP : -SCROLL_PAN_STEP);
    }

    // #2389 - if scroll up and at top, then go to previous image
    // if scroll down and at bottom, then go to next image
    if (newPositionY > maxY && positionY === maxY) {
      onLeftScroll(ev, scrollable, infinite);
    } else if (newPositionY < minY && positionY === minY) {
      onRightScroll(ev, scrollable, infinite);
    } else {
      scrollAttempts.current = 0;

      // ensure image doesn't go offscreen
      newPositionY = Math.max(newPositionY, minY);
      newPositionY = Math.min(newPositionY, maxY);

      setOffset({ x: offset.x, y: newPositionY });
    }

    ev.stopPropagation();
  }

  function onImageScroll(ev: React.WheelEvent) {
    const absDeltaY = Math.abs(ev.deltaY);
    const firstDeltaY = firstScroll.current;
    // detect infinite scrolling (mousepad, mouse with infinite scrollwheel)
    const infinite =
      // scrolling is infinite if deltaY is small
      absDeltaY < SCROLL_INFINITE_THRESHOLD ||
      // or if scroll events come quickly and the first one was small
      (firstDeltaY !== null &&
        Math.abs(firstDeltaY) < SCROLL_INFINITE_THRESHOLD);

    switch (getScrollMode(ev)) {
      case GQL.ImageLightboxScrollMode.Zoom: {
        let percent: number;
        if (infinite) {
          percent = 1 - ev.deltaY / ZOOM_FACTOR;
        } else {
          percent = ev.deltaY < 0 ? ZOOM_STEP : 1 / ZOOM_STEP;
        }
        setZoom(Math.min(zoom * percent, maxZoom));
        break;
      }
      case GQL.ImageLightboxScrollMode.PanY:
        onImageScrollPanY(ev, infinite);
        break;
    }
    if (firstDeltaY === null) {
      firstScroll.current = ev.deltaY;
    }
    if (absDeltaY >= SCROLL_GROUP_THRESHOLD) {
      inScrollGroup.current = true;
    } else if (absDeltaY <= SCROLL_GROUP_EXIT_THRESHOLD) {
      // only "exit" the scroll group if speed has slowed considerably
      inScrollGroup.current = false;
    }
    debouncedScrollReset();
  }

  function getMiddle(): IPoint {
    const [a, b] = pointers.current.values();
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
  }

  function getSpread() {
    const [a, b] = pointers.current.values();
    return Math.max(1, distance(a, b));
  }

  // Zoom so that the part of the image that was at `from` ends up at `to`.
  function zoomAround(
    newZoom: number,
    from: IPoint,
    to: IPoint,
    start: { zoom: number; offset: IPoint }
  ) {
    if (!container.current) return;
    const rect = container.current.getBoundingClientRect();
    const centreX = rect.left + rect.width / 2;
    const centreY = rect.top + rect.height / 2;
    const ratio = newZoom / start.zoom;

    setZoom(newZoom);
    setOffset({
      x: to.x - centreX - (from.x - centreX - start.offset.x) * ratio,
      y: to.y - centreY - (from.y - centreY - start.offset.y) * ratio,
    });
  }

  // The first zoom into a large image can block the browser while it draws the
  // image, so let it paint the busy indicator beforehand.
  function zoomInWhenPainted(zoomIn: () => void) {
    if (!isLargeImage || zoomedIn.current) {
      zoomIn();
      return;
    }

    zoomedIn.current = true;
    setBusy(true);
    // cannot fire while the browser is blocked
    window.setTimeout(() => setBusy(false), MIN_BUSY_MS);
    requestAnimationFrame(() => window.setTimeout(zoomIn, 0));
  }

  function onDoubleTap(point: IPoint) {
    if (Math.abs(zoom - 1) >= ZOOMED_THRESHOLD) {
      setZoom(1);
      setOffset(getInitialOffset(fitScale));
      return;
    }

    // zoom to native size, or further if that would hardly change anything
    const newZoom = Math.min(Math.max(1 / fitScale, 2), maxZoom);
    zoomInWhenPainted(() =>
      zoomAround(newZoom, point, point, { zoom, offset })
    );
  }

  function onTap(point: IPoint, time: number) {
    const previous = lastTap.current;
    if (
      previous &&
      time - previous.time < DOUBLE_TAP_MS &&
      distance(point, previous.point) < DOUBLE_TAP_DISTANCE
    ) {
      lastTap.current = null;
      onDoubleTap(point);
    } else {
      lastTap.current = { point, time };
    }
  }

  function onSwipe(axis: "x" | "y", moved: number, duration: number) {
    if (
      Math.abs(moved) < SWIPE_DISTANCE &&
      Math.abs(moved) / Math.max(1, duration) < SWIPE_VELOCITY
    ) {
      return;
    }

    if (axis === "x") {
      if (!navigationEnabled) return;
      if (moved > 0) onLeft();
      else onRight();
    } else if (moved > 0) {
      onClose();
    } else {
      onDelete?.();
    }
  }

  function onPointerDown(ev: React.PointerEvent) {
    const mouse = ev.pointerType === "mouse";
    if (ev.button !== 0 || (mouse && !isMedia(ev.target))) return;

    // keep receiving events when a mouse leaves the image, as touches do
    if (mouse) (ev.target as Element).setPointerCapture(ev.pointerId);

    const point = { x: ev.clientX, y: ev.clientY };
    pointers.current.set(ev.pointerId, point);

    if (pointers.current.size === 1) {
      gesture.current = {
        kind: "press",
        start: point,
        time: ev.timeStamp,
        mouse,
      };
    } else if (pointers.current.size === 2 && current) {
      gesture.current = {
        kind: "pinch",
        distance: getSpread(),
        middle: getMiddle(),
        zoom,
        offset,
      };
      zoomedIn.current = true;
      setPinching(true);
    } else {
      gesture.current = null;
    }
  }

  function onPointerMove(ev: React.PointerEvent) {
    if (!pointers.current.has(ev.pointerId)) return;

    const point = { x: ev.clientX, y: ev.clientY };
    pointers.current.set(ev.pointerId, point);

    const g = gesture.current;
    if (g?.kind === "press") {
      if (distance(point, g.start) < (g.mouse ? MOUSE_SLOP : TOUCH_SLOP)) {
        return;
      }

      // Only an image that is not zoomed in can be swiped, and only in a
      // direction in which there is nothing to pan to.
      const axis =
        Math.abs(point.x - g.start.x) > Math.abs(point.y - g.start.y)
          ? "x"
          : "y";
      if (!g.mouse && zoom < 1 + ZOOMED_THRESHOLD && limits[axis] < 1) {
        gesture.current = { ...g, kind: "swipe", axis };
      } else {
        gesture.current = { kind: "pan", last: point };
        panBy(point.x - g.start.x, point.y - g.start.y);
      }
    } else if (g?.kind === "pan") {
      gesture.current = { kind: "pan", last: point };
      panBy(point.x - g.last.x, point.y - g.last.y);
    } else if (g?.kind === "pinch") {
      const newZoom = Math.min((g.zoom * getSpread()) / g.distance, maxZoom);
      zoomAround(newZoom, g.middle, getMiddle(), g);
    }
  }

  function onPointerUp(ev: React.PointerEvent) {
    if (!pointers.current.delete(ev.pointerId)) return;

    const g = gesture.current;
    const point = { x: ev.clientX, y: ev.clientY };
    gesture.current = null;
    setPinching(false);

    if (g?.kind === "pinch") {
      // carry on with the finger that is still down
      const [last] = pointers.current.values();
      gesture.current = { kind: "pan", last };
    } else if (g?.kind === "swipe") {
      onSwipe(g.axis, point[g.axis] - g.start[g.axis], ev.timeStamp - g.time);
    } else if (g?.kind === "press" && isMedia(ev.target)) {
      if (!g.mouse) {
        onTap(point, ev.timeStamp);
      } else if (ev.timeStamp - g.time <= MOUSE_CLICK_MS) {
        const { left, width: w } = (
          ev.target as Element
        ).getBoundingClientRect();
        if (point.x >= left + w / 2) onRight();
        else onLeft();
      }
    }
  }

  // the browser or system has taken over, so the gesture must have no effect
  function onPointerCancel(ev: React.PointerEvent) {
    pointers.current.delete(ev.pointerId);
    gesture.current = null;
    setPinching(false);
  }

  const ImageView = isVideo ? "video" : "img";

  return (
    <div
      ref={container}
      className={`${CLASSNAME_IMAGE}`}
      onWheel={(e) => onContainerScroll(e)}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerCancel}
    >
      {fitScale ? (
        /* The transform is applied to this wrapper rather than the <img>
           to work around a Safari rendering bug: `transform: scale` on
           an <img> with very large intrinsic dimensions distorts the
           image's aspect ratio. See #5087. */
        <div
          className={`${CLASSNAME_IMAGE}-wrapper`}
          style={{
            transform: `translate(calc(-50% + ${offset.x}px), calc(-50% + ${offset.y}px)) scale(${scale})`,
          }}
        >
          <source srcSet={src} media="(min-width: 800px)" />
          {/* XXbiome-ignore jsx-a11y/no-noninteractive-element-interactions */}
          <ImageView
            loop={isVideo}
            src={src}
            alt=""
            draggable={false}
            style={{ touchAction: "none" }}
            onWheel={current ? (e) => onImageScroll(e) : undefined}
          />
        </div>
      ) : undefined}
      {isLargeImage && current && !pinching ? (
        /* Always rendered, as an animation that is already running keeps going
           while the browser is blocked, but a new one would not start. Removed
           during a pinch, which it would slow down. */
        <div
          className={cx(`${CLASSNAME_IMAGE}-busy`, { active: busy })}
          aria-hidden={!busy}
        >
          <LoadingIndicator inline message="" />
        </div>
      ) : undefined}
    </div>
  );
};
