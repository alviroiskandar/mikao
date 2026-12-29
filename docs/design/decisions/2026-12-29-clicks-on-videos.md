# 2026-12-29: a click on a video opens it, until it plays in the page

A click on the picture of a video opens the viewer. Once the video has been
played in the page, by the controls below its picture, all clicks on it are
for these controls. Its name below opens the viewer at any time, and the video
then goes on from the same place.

The controls are those of the browser. A script hears of a click on them as of
one on the video, and cannot tell a click on the button for the sound from one
on the picture. So nothing listens to the video itself. A button without a
look lies over its picture and leaves the lower part free, where all browsers
have the controls. It is there only as long as nobody has played the video
here, since a click on one that plays is expected to stop it.

The name is a link to the original, as before, for the keyboard, screen
readers and tabs.

Rejected:

- Opening the viewer with every click on the video. One could not stop it or
  turn off its sound in the page.
- Only a button beside the video. A click on the picture is what people try
  first, and photos do the same.
- Controls of mikao's own. They would have to do again what browsers do well:
  subtitles, casting, full screen, keys and the ways of each phone.
- Playing at once in the viewer. A video could start with sound where nobody
  expects it. One that was playing in the page does go on.

Cost: in a browser whose controls cover the whole picture, those in its upper
part cannot be reached before the video plays or is open in the viewer.
