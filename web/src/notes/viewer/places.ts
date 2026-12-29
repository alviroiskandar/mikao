/** Where a video stands, and how it sounds. */
export interface Place {
  time: number;
  playing: boolean;
  muted: boolean;
  volume: number;
}

/** Where the videos of a note stand, by the id of their file. */
export type Places = Map<string, Place>;

export const placeOf = (video: HTMLVideoElement): Place => ({
  time: video.currentTime,
  playing: !video.paused && !video.ended,
  muted: video.muted,
  volume: video.volume,
});

export function moveTo(video: HTMLVideoElement, place: Place) {
  if (video.currentTime !== place.time) video.currentTime = place.time;
  video.muted = place.muted;
  video.volume = place.volume;
}
