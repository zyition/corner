(function(){
  var D=window.CORNER_I18N||{zh:{},en:{}};
  function pick(){
    try{var s=localStorage.getItem("corner.lang");if(s==="zh"||s==="en")return s;}catch(e){}
    var n=(navigator.language||"en").toLowerCase();
    return n.indexOf("zh")===0?"zh":"en";
  }
  function apply(lang){
    var d=D[lang]||{};
    var els=document.querySelectorAll("[data-i18n],[data-i18n-aria],[data-i18n-ph]");
    for(var i=0;i<els.length;i++){
      var el=els[i];
      var key=el.getAttribute("data-i18n")||el.getAttribute("data-i18n-aria")||el.getAttribute("data-i18n-ph");
      var s=d[key];
      if(typeof s!=="string")continue;
      var n=el.getAttribute("data-i18n-n");
      if(n!==null){
        var one=d[key+".one"];
        if(n==="1"&&typeof one==="string")s=one;
        s=s.replace("%d",n);
      }
      if(el.hasAttribute("data-i18n-aria"))el.setAttribute("aria-label",s);
      if(el.hasAttribute("data-i18n-ph")){el.setAttribute("placeholder",s);el.setAttribute("aria-label",s);}
      else if(!el.hasAttribute("data-i18n-aria"))el.textContent=s;
    }
    document.documentElement.lang=lang;
    window.CORNER_LANG=lang;
    window.CORNER_T=function(k,fb){var t=D[window.CORNER_LANG]||{};return typeof t[k]==="string"?t[k]:(fb||k);};
    document.dispatchEvent(new Event("corner:lang"));
  }
  window.CORNER_APPLY=function(){apply(window.CORNER_LANG||pick());};
  window.CORNER_SET_LANG=function(l){try{localStorage.setItem("corner.lang",l);}catch(e){}apply(l);};
  apply(pick());
})();
