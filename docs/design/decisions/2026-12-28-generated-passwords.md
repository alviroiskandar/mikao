# 2026-12-28: the web interface makes up passwords for others

An administrator who creates a user or resets a password in the web
interface gets a random password to pass on, and cannot choose one.

Rejected: a field for the password, alone or besides the random one.
People choose the same password for several users, or one that can be
guessed, and nothing makes the user change it. The command line still
takes a chosen password, since scripts may have one from elsewhere. A
field can be added later without changing anything else.
