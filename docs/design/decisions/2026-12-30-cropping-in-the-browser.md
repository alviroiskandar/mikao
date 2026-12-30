# 2026-12-30: photos are shown and cropped in the browser

An attached photo shows at once, from the file that was chosen. A click on it
opens a dialog for the alt text and for cropping. The list itself has no fields:
most people attach a photo and go on writing.

The policy of the pages allows pictures from "https:" only, and none from "blob:"
or "data:", which what others have written could then use as well. So the
browser reads the file with `createImageBitmap`, and mikao draws it on a canvas.

A cropped photo is a new file, which the browser makes and uploads. What was cut
off never leaves the browser again:

- The file in the draft stays the whole photo until the new one has arrived. As
  long as that is so, nothing can be posted, also after a failure or if the page
  was left meanwhile. The author tries again, or says that it stays as it is.
- Files for other accounts go by the id of the file in the draft, and a cropped
  photo has another one. So an account that had a copy of the whole gets the part.
- Who chooses files again after a reload has only the whole photo. mikao does not
  take it in place of a cropped one.
- The new file has nothing that the camera wrote down. It could have a small copy
  of the whole.

The whole photo stays in the drive of the account where files stay, and the
dialog says so. mikao does not delete it: other notes can have the same file, as
Misskey gives the same one for the same content.

Only what stands still can be cropped, as one picture would be left of the
others. The bytes say whether it does. A type comes from the name of the file.

Rejected:

- Cropping on the server. mikao stores no files, and would have to decode
  pictures by strangers.
- Allowing "blob:" in the policy, for the sake of a simpler preview.
- Posting the whole photo if the cropped one does not arrive. Nobody crops a
  photo without a reason, and that can be what is on its edge.
