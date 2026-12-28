/**
 * Common emoji by category, each with words to find it by. Any other one can
 * be typed into a text.
 */
const lists: Record<string, string> = {
  Faces: `
😀 grin happy smile|😄 smile happy laugh|😁 beaming grin|😆 laugh|😅 sweat relief|🤣 rofl laugh|😂 joy tears laugh
🙂 slight smile|🙃 upside down|😉 wink|😊 blush smile|😇 angel halo|🥰 love hearts|😍 heart eyes love|🤩 star eyes wow
😘 kiss|😋 yum tasty|😛 tongue|😜 wink tongue|🤪 zany crazy|🤗 hug|🤭 giggle oops|🤫 quiet shush|🤔 think hmm
🤐 zipper secret|😐 neutral|😑 expressionless|😶 silent|😏 smirk|😒 unamused|🙄 eye roll|😬 grimace|😌 relieved calm
😔 sad pensive|😪 sleepy|😴 sleep|😷 mask sick|🤒 fever sick|🤢 nausea sick|🤮 vomit sick|🤧 sneeze cold|🥵 hot|🥶 cold freeze
😵 dizzy|🤯 mind blown|🤠 cowboy|🥳 party celebrate|😎 cool sunglasses|🤓 nerd|😕 confused|😟 worried|☹️ frown sad
😮 surprised open mouth|😲 astonished|😳 flushed|🥺 pleading please|😨 fear|😰 anxious|😥 sad sweat|😢 cry sad|😭 sob cry
😱 scream fear|😖 confounded|😞 disappointed|😓 sweat|😩 weary|😫 tired|🥱 yawn bored|😤 huff proud|😡 angry rage|😠 angry
🤬 swear curse|😈 devil|💀 skull dead|💩 poop|🤡 clown|👻 ghost|👽 alien|🤖 robot|😺 cat smile|🙈 monkey see no evil|🙉 monkey hear no evil|🙊 monkey speak no evil`,
  People: `
👋 wave hello bye|✋ hand stop|👌 ok|✌️ victory peace|🤞 fingers crossed luck|🤟 love you|🤘 rock|👈 left|👉 right|👆 up|👇 down
👍 thumbs up yes good like|👎 thumbs down no bad|✊ fist|👊 punch|👏 clap applause|🙌 raise hands hooray|👐 open hands
🤝 handshake deal|🙏 pray thanks please|✍️ write|💪 strong muscle|👀 eyes look|🧠 brain|👶 baby|🧒 child|🧑 person|👩 woman|👨 man
🙋 raise hand question|🙇 bow sorry|🤦 facepalm|🤷 shrug|🏃 run|💃 dance|🛌 bed sleep|👪 family`,
  Hearts: `
❤️ red heart love|🧡 orange heart|💛 yellow heart|💚 green heart|💙 blue heart|💜 purple heart|🖤 black heart|🤍 white heart
💔 broken heart|💕 two hearts|💖 sparkling heart|💘 arrow heart|💯 hundred perfect|💢 anger|💥 boom|💫 dizzy star|💦 sweat drops|💤 sleep zzz`,
  Nature: `
🐶 dog|🐱 cat|🐭 mouse|🐰 rabbit|🦊 fox|🐻 bear|🐼 panda|🐯 tiger|🦁 lion|🐮 cow|🐷 pig|🐸 frog|🐵 monkey|🐔 chicken|🐧 penguin|🐦 bird
🦆 duck|🦉 owl|🐺 wolf|🐴 horse|🦄 unicorn|🐝 bee|🐛 bug|🦋 butterfly|🐌 snail|🐢 turtle|🐍 snake|🐙 octopus|🐟 fish|🐬 dolphin|🐳 whale
🌸 cherry blossom flower|🌹 rose flower|🌻 sunflower|🌱 seedling plant|🌲 tree|🍀 clover luck|🍁 maple leaf autumn|🌍 earth world
🌙 moon|⭐ star|🌟 glowing star|✨ sparkles|⚡ lightning|🔥 fire hot|🌈 rainbow|☀️ sun|☁️ cloud|🌧️ rain|❄️ snow cold|🌊 wave sea`,
  Food: `
🍎 apple|🍌 banana|🍓 strawberry|🍇 grapes|🍉 watermelon|🍋 lemon|🍑 peach|🍅 tomato|🥑 avocado|🌶️ chili hot|🌽 corn|🍞 bread|🧀 cheese
🍔 burger|🍟 fries|🍕 pizza|🌮 taco|🍣 sushi|🍜 ramen noodles|🍙 rice ball onigiri|🍛 curry|🍰 cake|🎂 birthday cake|🍪 cookie|🍫 chocolate
🍦 ice cream|🍩 donut|☕ coffee|🍵 tea|🍺 beer|🍻 cheers beer|🥂 toast champagne|🍷 wine`,
  Things: `
⚽ football soccer|🏀 basketball|🎮 game|🎲 dice|🎨 art|🎵 music note|🎤 microphone sing|🎸 guitar|🎬 film movie|📷 camera photo|📱 phone
💻 laptop computer|⌨️ keyboard|💡 idea light|📚 books|✏️ pencil|📝 memo write|📌 pin|📎 clip|🔒 lock|🔑 key|🔨 hammer|🔧 wrench tool
⚙️ gear settings|💊 pill medicine|🎁 gift present|🎉 party tada celebrate|🎊 confetti|🎈 balloon|🏆 trophy win|🥇 gold medal first|💰 money
🚗 car|🚲 bicycle|🚆 train|✈️ plane travel|🚀 rocket launch|⛵ boat|🏠 house home|🏢 office building|⏰ alarm clock|📅 calendar`,
  Symbols: `
✅ check done yes|❌ cross no wrong|⭕ circle|❓ question|❗ exclamation|⚠️ warning|🚫 forbidden|♻️ recycle|➕ plus|➖ minus|➡️ right arrow|⬅️ left arrow
⬆️ up arrow|⬇️ down arrow|🔁 repeat|🆗 ok|🆕 new|🔴 red circle|🟢 green circle|🔵 blue circle|🏁 finish flag|🚩 flag|🏳️‍🌈 rainbow flag pride`,
};

export interface UnicodeEmoji {
  emoji: string;
  /** Words to find it by; the first ones name it. */
  words: string;
  category: string;
}

export const unicodeEmojis: UnicodeEmoji[] = Object.entries(lists).flatMap(
  ([category, list]) =>
    list
      .trim()
      .split(/[|\n]/)
      .map((entry) => {
        const space = entry.indexOf(" ");
        return {
          emoji: entry.slice(0, space),
          words: entry.slice(space + 1),
          category,
        };
      }),
);
