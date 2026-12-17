(() => {
  "use strict";

  const key=name=>typeof name==="string"?name.normalize("NFC").toLowerCase():"";
  const word="[\\p{L}\\p{M}\\p{N}_@]";
  function mentions(msg,nickname){
    const name=key(nickname);
    if(!name||key(msg?.sender)===name||typeof msg?.text!=="string")return false;
    // Names may include spaces, umlauts and regular expression punctuation.
    // An @ in the middle of a word (an email address) is not a mention.
    const literal=name.replace(/[.*+?^\${}()|[\]\\]/g,"\\$&");
    return new RegExp("(?<!"+word+")@?"+literal+"(?!"+word+")","u").test(key(msg.text));
  }

  function create(){
    let scope="",own="",last=0,present=new Map();
    const silent=new Set(),watched=new Set();
    function reset(){
      scope=own="";
      last=0;
      present.clear();
      silent.clear();
      watched.clear();
    }
    const muted=name=>silent.has(key(name));
    const watching=name=>watched.has(key(name));
    function toggle(set,name){
      const id=key(name);
      if(!scope||!id||id===own||set.delete(id))return false;
      if(set===watched&&!present.has(id))return false;
      set.add(id);
      return true;
    }
    function update(lobby){
      const result={received:0,mentions:0,returned:[]};
      if(!lobby?.connected||!lobby.connection||!lobby.roomId||!lobby.server||!lobby.nickname||!lobby.roomName){
        reset();
        return result;
      }
      const next=JSON.stringify([lobby.connection,lobby.server,lobby.nickname,lobby.roomId,lobby.roomName]);
      const count=Number.isSafeInteger(lobby.chatReceived)&&lobby.chatReceived>=0?lobby.chatReceived:0;
      if(next!==scope){
        reset();
        scope=next;
        own=key(lobby.nickname);
        last=count; // No alerts for history already present on entry.
      }
      if(Array.isArray(lobby.players)){
        const current=new Map();
        for(const p of lobby.players){
          const id=key(p?.name);
          if(id&&id!==own)current.set(id,p.name);
        }
        // A replacement ID or a change of spelling alone is not a return.
        for(const id of watched){
          if(!present.has(id)&&current.has(id)){
            result.returned.push(current.get(id));
            watched.delete(id);
          }
        }
        present=current;
      }
      // Go increments chatReceived only for incoming room messages. Walk
      // backwards past local echoes, even when all 50 lines look identical.
      const chat=lobby.chat||[];
      let pending=Math.max(0,count-last);
      last=Math.max(last,count);
      for(let i=chat.length-1;i>=0&&pending>0;i--){
        const msg=chat[i];
        if(key(msg.sender)===own)continue;
        pending--;
        if(muted(msg.sender))continue;
        result.received++;
        if(mentions(msg,lobby.nickname))result.mentions++;
      }
      // We cannot attribute lines already evicted from the rolling history.
      // With a mute active, notify only about known unmuted senders.
      if(!silent.size)result.received+=pending;
      return result;
    }
    return {
      update,reset,mentions,muted,watching,
      visible:chat=>chat.filter(msg=>!muted(msg.sender)),
      toggleMute:name=>toggle(silent,name),
      toggleWatch:name=>toggle(watched,name)
    };
  }

  if(typeof module==="object"&&module.exports)module.exports={create};
  else window.BngRoomTools={create};
})();
