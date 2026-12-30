# 2026-12-29: posts that are scheduled together are posts of their own

A note that several accounts are to post later becomes a scheduled post for
each. They have the same `crosspost_id`. Whatever the whole is like follows from
the posts and is stored nowhere.

- Sending needs nothing new. That each is sent once, whatever is killed and
  however many schedulers run, is proved for single posts. So is what a restored
  backup does.
- One account that is disabled, or whose server is down, does not hold up others.
- Every operation for a single post works.

Rejected:

- One post with several accounts. Its state would be one for each account, with
  tries, problems and decisions, and everything that reads or changes scheduled
  posts would have to know that.
- Sending all or none. Servers cannot do that, and holding back all because one
  account cannot post is rarely what its author wants.
- Changing those that can still be changed if one is out already. The accounts
  would then have posted different things without their author having seen it.
  They are asked first. Canceling is the other way around: whoever wants to stop
  something is best served by stopping what one can.
