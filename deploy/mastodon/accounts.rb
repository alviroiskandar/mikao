# Makes the accounts of a local instance that are missing, with the password
# that stands on standard input. "make mastodon-up" runs it inside the
# instance, since only that can make accounts without sending mail.

password = $stdin.read.strip
abort "no password" if password.empty?

# Tests change carol and dave, one at a time.
%w(alice bob carol dave erin).each do |name|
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

# What only a server can make that federates: erin has gone on as bob, and rita
# is on another server, which does not exist and never answers.
Account.find_local!("erin").update!(moved_to_account: Account.find_local!("bob"))
remote = "https://remote.example/users/rita"
Account.find_or_create_by!(username: "rita", domain: "remote.example") do |rita|
  rita.assign_attributes(
    protocol: :activitypub, uri: remote, url: remote, inbox_url: "#{remote}/inbox",
    public_key: OpenSSL::PKey::RSA.new(2048).public_key.to_pem, last_webfingered_at: Time.now.utc
  )
end
