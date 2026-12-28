# 2026-12-28: native Misskey login tokens are refused

mikao accepts access tokens, through MiAuth or pasted, and refuses
Misskey's 16-character native tokens. Those can change the password and
delete the account, so a leak of mikao's database and key would cost
users their accounts instead of a revocable key.
