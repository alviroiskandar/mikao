# 2026-12-29: the viewer has an entry in the history

Opening the viewer for photos and videos adds an entry to the history of the
browser. Going back then closes it and stays on the page. Closing it in
another way takes the entry away again.

On phones, the gesture or button for going back is how people close what lies
over a page. Without the entry, it would leave the timeline they were reading.

The entry has the same URL and the same name as that of the page. The
navigation takes entries with the same name for the same page, so it knows
nothing of the viewer.

Rejected:

- `CloseWatcher`, and what dialogs do by themselves. Only the gesture on
  Android closes them, not the button of a browser on a computer, and not all
  browsers have it.
- A URL for each file, such as `#photo-2`. One could link to it and load it
  again, but the same note can be on a page several times, and a part of a
  page beside others has no URL of its own.

Cost: after the page is loaded again with the viewer open, or after going
forward to it once it was closed, the page shows without the viewer, and the
next step back only leads to the same page.
