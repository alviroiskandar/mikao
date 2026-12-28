# Makes the accounts alice and bob on a local instance, with the password
# that stands on standard input. "make mastodon-up" runs it inside the
# instance, since only that can make accounts without sending mail.

password = $stdin.read.strip
abort "no password" if password.empty?

%w(alice bob).each do |name|
  user = User.joins(:account).find_by(accounts: { username: name, domain: nil })
  user ||= User.new(email: "#{name}@example.com", account_attributes: { username: name })
  user.assign_attributes(
    password: password, agreement: true,
    confirmed_at: Time.now.utc, bypass_registration_checks: true
  )
  # It would look for the mail server of example.com.
  user.save!(validate: false)
  user.approve! unless user.approved?
end
