//go:build ios

#import <UIKit/UIKit.h>

extern void mirageFieldFocus(int token, int active);
extern void mirageFieldEdit(int token, void *bytes, int length, int submit);

static UIView *findGioView(UIView *root) {
    if ([root isKindOfClass:NSClassFromString(@"GioView")]) return root;
    for (UIView *child in root.subviews) {
        UIView *found = findGioView(child);
        if (found) return found;
    }
    return nil;
}

static UIView *fieldHost(void) {
    for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
        if (![scene isKindOfClass:UIWindowScene.class]) continue;
        for (UIWindow *window in ((UIWindowScene *)scene).windows) {
            if (window.isKeyWindow) return findGioView(window);
        }
    }
    return nil;
}

@interface MirageField : NSObject <UITextFieldDelegate, UITextViewDelegate>
@property(nonatomic, retain) UIView<UITextInput> *view;
@property(nonatomic, retain) UIColor *ink;
@property(nonatomic, retain) UIColor *paper;
@property(nonatomic) int token;
@property(nonatomic) BOOL requestedFocus;
@end

@implementation MirageField
- (void)dealloc {
    [_view removeFromSuperview];
    [_view release];
    [_ink release];
    [_paper release];
    [super dealloc];
}
- (NSString *)text {
    if ([_view isKindOfClass:UITextField.class]) return ((UITextField *)_view).text;
    return ((UITextView *)_view).text;
}
- (void)send:(BOOL)submit {
    NSData *text = [self.text dataUsingEncoding:NSUTF8StringEncoding];
    mirageFieldEdit(_token, (void *)text.bytes, (int)text.length, submit);
}
- (void)changed {
    [self send:NO];
}
- (void)textViewDidChange:(UITextView *)sender {
    [self changed];
}
- (BOOL)textFieldShouldReturn:(UITextField *)sender {
    [self send:YES];
    [sender resignFirstResponder];
    return NO;
}
- (void)style:(BOOL)active {
    _view.backgroundColor = active ? _paper : UIColor.clearColor;
    UIColor *color = active ? _ink : UIColor.clearColor;
    if ([_view isKindOfClass:UITextField.class])
        ((UITextField *)_view).textColor = color;
    else
        ((UITextView *)_view).textColor = color;
}
- (void)textFieldDidBeginEditing:(UITextField *)sender {
    [self style:YES];
    mirageFieldFocus(_token, 1);
}
- (void)textFieldDidEndEditing:(UITextField *)sender {
    [self style:NO];
    mirageFieldFocus(_token, 0);
}
- (void)textViewDidBeginEditing:(UITextView *)sender {
    [self style:YES];
    mirageFieldFocus(_token, 1);
}
- (void)textViewDidEndEditing:(UITextView *)sender {
    [self style:NO];
    mirageFieldFocus(_token, 0);
}

- (instancetype)initWithSpec:(NSDictionary *)s {
    if (!(self = [super init])) return nil;
    _token = [s[@"Token"] intValue];
    BOOL dark = [s[@"Dark"] boolValue];
    self.ink = dark ? UIColor.whiteColor : UIColor.blackColor;
    self.paper = dark ? [UIColor colorWithWhite:0.18 alpha:1] : UIColor.whiteColor;
    CGFloat size = [s[@"Size"] doubleValue], pad = [s[@"Padding"] doubleValue];
    UIFont *font = [s[@"Mono"] boolValue]
                       ? [UIFont monospacedSystemFontOfSize:size weight:UIFontWeightRegular]
                       : [UIFont systemFontOfSize:size];
    if ([s[@"Multiline"] boolValue]) {
        UITextView *v = [[[UITextView alloc] initWithFrame:CGRectZero] autorelease];
        v.font = font;
        v.text = s[@"Text"];
        v.delegate = self;
        v.textContainer.lineFragmentPadding = 0;
        v.textContainerInset = UIEdgeInsetsMake(pad, pad, pad, pad);
        self.view = v;
    } else {
        UITextField *v = [[[UITextField alloc] initWithFrame:CGRectZero] autorelease];
        v.font = font;
        v.secureTextEntry = [s[@"Password"] boolValue];
        v.text = s[@"Text"];
        v.delegate = self;
        v.leftView = [[[UIView alloc] initWithFrame:CGRectMake(0, 0, pad, 1)] autorelease];
        v.leftViewMode = UITextFieldViewModeAlways;
        v.returnKeyType = UIReturnKeyDone;
        [v addTarget:self action:@selector(changed) forControlEvents:UIControlEventEditingChanged];
        self.view = v;
    }
    _view.accessibilityLabel = s[@"Label"];
    _view.accessibilityHint = s[@"Hint"];
    [self style:NO];
    return self;
}
- (void)apply:(NSDictionary *)s host:(UIView *)host {
    CGFloat scale = host.contentScaleFactor;
    _view.frame = CGRectMake([s[@"X"] doubleValue] / scale, [s[@"Y"] doubleValue] / scale,
                             [s[@"W"] doubleValue] / scale, [s[@"H"] doubleValue] / scale);
    if (_view.superview != host) [host addSubview:_view];
    if (!_view.isFirstResponder && ![self.text isEqualToString:s[@"Text"]]) {
        if ([_view isKindOfClass:UITextField.class])
            ((UITextField *)_view).text = s[@"Text"];
        else
            ((UITextView *)_view).text = s[@"Text"];
    }
    BOOL focus = [s[@"Focus"] boolValue];
    if (focus && !_requestedFocus && !_view.isFirstResponder) [_view becomeFirstResponder];
    _requestedFocus = focus;
}
@end

void mirageFieldLayout(void *bytes, int length) {
    NSData *snapshot = [[NSData alloc] initWithBytes:bytes length:length];
    dispatch_async(dispatch_get_main_queue(), ^{
      static NSMutableDictionary *fields;
      if (!fields) fields = [[NSMutableDictionary alloc] init];
      UIView *host = fieldHost();
      if (!host) return;
      NSMutableSet *keep = [NSMutableSet set];
      for (NSDictionary *spec in [NSJSONSerialization JSONObjectWithData:snapshot
                                                                 options:0
                                                                   error:NULL]) {
          NSNumber *key = spec[@"Token"];
          [keep addObject:key];
          MirageField *entry = fields[key];
          if (!entry) fields[key] = entry = [[[MirageField alloc] initWithSpec:spec] autorelease];
          [entry apply:spec host:host];
      }
      for (NSNumber *key in fields.allKeys) {
          if (![keep containsObject:key]) [fields removeObjectForKey:key];
      }
    });
    [snapshot release];
}
