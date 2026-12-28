# 2026-12-28: Only Go knows which page a URL shows

Go picks the page for a URL and names it in the data it sends. React
finds the component by that name. For a navigation the browser asks Go
for the next URL's page instead of looking it up itself.

Rejected:

- A router library such as React Router. Go needs the routes in any
  case, for status codes, permissions and loading data, so a second
  table would only be able to disagree with it. What is left, following
  links and the back button, is a few dozen lines.

Cost: every navigation needs an answer from the server, even to a page
whose data the browser already has.
